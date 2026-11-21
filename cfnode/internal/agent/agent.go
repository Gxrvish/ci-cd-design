// Package agent runs one node's apps. Every 2 s it reads the node's desired state, makes Docker match it, checks
// the apps' health and reports what it sees (ADR-0005): the control plane decides, the agent acts and reports facts.
//
// It keeps nothing on disk. After a restart, the label on each container tells it which deployment the container
// runs, so it continues from what is there, like a Kubernetes controller.
package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"cloudforge/cfnode/internal/api"
	"cloudforge/cfnode/internal/docker"
)

// Label marks the containers the agent runs. Its value is the deployment's id.
const Label = "cloudforge.deployment"

const (
	interval      = 2 * time.Second   // a round, and a health check, every 2 s (contracts/v1.yaml)
	inARow        = 3                 // 3 good answers in a row make an app healthy; then 3 bad ones unhealthy
	startWindow   = 120 * time.Second // an app that isn't healthy by then is unhealthy
	networkPrefix = "cf-env-"         // the agent's networks, one per environment (ADR-0010)
)

// API is the part of the node API that the agent calls. *api.Client has these methods.
type API interface {
	Desired(ctx context.Context) (api.DesiredState, error)
	Observe(ctx context.Context, seen api.ObservedState) error
}

// Docker is the part of the Docker daemon that the agent uses. *docker.Client has these methods.
type Docker interface {
	Networks(ctx context.Context, prefix string) ([]string, error)
	CreateNetwork(ctx context.Context, name, subnet string) error
	RemoveNetwork(ctx context.Context, name string) error
	Containers(ctx context.Context, label string) ([]docker.Container, error)
	Pull(ctx context.Context, image string, auth docker.Auth) error
	Run(ctx context.Context, spec docker.Spec) error
	Remove(ctx context.Context, id string) error
}

// Agent makes one node match its desired state. Fill in its exported fields, then call Run.
type Agent struct {
	API    API
	Docker Docker
	Login  docker.Auth                                // the registry login for pulls
	Probe  func(ctx context.Context, url string) bool // one health check: Probe, or a fake in tests

	histories map[int64]*history // the health checks of each running deployment, by its id
}

// Run does a round every 2 s until ctx is cancelled. A refused credential (401) stops it with an error. Any other
// failure is logged, and the next round tries again.
func (a *Agent) Run(ctx context.Context) error {
	for {
		err := a.round(ctx)
		if errors.Is(err, api.ErrUnauthorized) {
			return err
		}
		if err != nil && ctx.Err() == nil {
			slog.Warn("round failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(interval):
		}
	}
}

// round reads the desired state, makes Docker match it, checks health, and reports, in the contract's order.
func (a *Agent) round(ctx context.Context) error {
	if a.histories == nil {
		a.histories = map[int64]*history{}
	}
	desired, err := a.API.Desired(ctx)
	if err != nil {
		return err
	}
	networks, err := a.Docker.Networks(ctx, networkPrefix)
	if err != nil {
		return err
	}
	for _, n := range desired.Networks {
		if !slices.Contains(networks, n.Name) {
			if err := a.Docker.CreateNetwork(ctx, n.Name, n.Subnet); err != nil {
				return err
			}
		}
	}
	containers, err := a.keepListed(ctx, desired.Deployments)
	if err != nil {
		return err
	}
	seen := api.ObservedState{Generation: desired.Generation, Deployments: []api.Observation{}, RoutedDeploymentIDs: []int64{}}
	for _, d := range desired.Deployments {
		seen.Deployments = append(seen.Deployments, a.observe(ctx, d, containers[d.ID]))
	}
	for _, name := range networks {
		listed := slices.ContainsFunc(desired.Networks, func(n api.Network) bool { return n.Name == name })
		if !listed { // the daemon refuses while a container is attached; the next round tries again
			if err := a.Docker.RemoveNetwork(ctx, name); err != nil {
				slog.Debug("network kept", "network", name, "error", err)
			}
		}
	}
	return a.API.Observe(ctx, seen)
}

// keepListed removes the labeled containers that no deployment lists, and returns the others by deployment id.
func (a *Agent) keepListed(ctx context.Context, listed []api.Deployment) (map[int64]docker.Container, error) {
	all, err := a.Docker.Containers(ctx, Label)
	if err != nil {
		return nil, err
	}
	kept := map[int64]docker.Container{}
	for _, c := range all {
		id, _ := strconv.ParseInt(c.Labels[Label], 10, 64)
		if slices.ContainsFunc(listed, func(d api.Deployment) bool { return d.ID == id }) {
			kept[id] = c
			continue
		}
		if err := a.Docker.Remove(ctx, c.ID); err != nil {
			return nil, err
		}
		delete(a.histories, id)
		slog.Info("container removed", "deployment", id)
	}
	return kept, nil
}

// observe starts the deployment's container if it has none, or checks the one it has. c is empty when there is none.
func (a *Agent) observe(ctx context.Context, d api.Deployment, c docker.Container) api.Observation {
	switch {
	case c.ID == "":
		if err := a.start(ctx, d); err != nil {
			slog.Warn("start failed", "deployment", d.ID, "error", err)
			return api.Observation{ID: d.ID, Health: "exited", Detail: err.Error()}
		}
		a.histories[d.ID] = &history{since: time.Now()}
		return api.Observation{ID: d.ID, Health: "starting"}
	case c.State != "running":
		return api.Observation{ID: d.ID, Health: "exited", Detail: c.Status}
	}
	h := a.histories[d.ID]
	if h == nil { // the agent restarted while the container ran: its checks start over
		h = &history{since: time.Now()}
		a.histories[d.ID] = h
	}
	ip := c.NetworkSettings.Networks[d.Network].IPAddress
	h.record(a.Probe(ctx, fmt.Sprintf("http://%s:%d%s", ip, d.Port, d.HealthPath)))
	return api.Observation{ID: d.ID, Health: h.health(time.Now())}
}

// start pulls the deployment's image by digest, and runs it as cf-d<id> with PORT set.
func (a *Agent) start(ctx context.Context, d api.Deployment) error {
	if err := a.Docker.Pull(ctx, d.Image, a.Login); err != nil {
		return err
	}
	var env []string
	for _, v := range d.Env {
		env = append(env, v.Name+"="+v.Value)
	}
	slog.Info("starting", "deployment", d.ID, "image", d.Image)
	return a.Docker.Run(ctx, docker.Spec{
		Name:    fmt.Sprintf("cf-d%d", d.ID),
		Image:   d.Image,
		Network: d.Network,
		Env:     append(env, fmt.Sprintf("PORT=%d", d.Port)), // last, so the contract's PORT wins
		Labels:  map[string]string{Label: strconv.FormatInt(d.ID, 10)},
		CPUs:    d.Limits.CPUs,
		Memory:  d.Limits.MemoryBytes,
		Pids:    d.Limits.Pids,
	})
}

// history holds one container's health checks since the agent started it, or first saw it running.
type history struct {
	since      time.Time
	good, bad  int  // answers in a row
	wasHealthy bool // it had 3 good answers in a row once
}

func (h *history) record(good bool) {
	if good {
		h.good, h.bad = h.good+1, 0
	} else {
		h.good, h.bad = 0, h.bad+1
	}
	h.wasHealthy = h.wasHealthy || h.good >= inARow
}

// health is the container's health, as contracts/v1.yaml defines it (DeploymentObservation).
func (h *history) health(now time.Time) string {
	switch {
	case h.wasHealthy && h.bad >= inARow, !h.wasHealthy && now.Sub(h.since) > startWindow: // a comma means "or"
		return "unhealthy"
	case h.wasHealthy:
		return "healthy"
	default:
		return "starting"
	}
}

// probeClient follows no redirect: a 3xx answer is good anyway, and following one would let a hostile app send
// the agent, which runs as root on the host's network, to any address. Each check opens a new connection.
var probeClient = &http.Client{
	Transport:     &http.Transport{DisableKeepAlives: true}, // and no proxy from the environment
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Timeout:       2 * time.Second,
}

// Probe is one health check: GET url, within 2 s. A 2xx or 3xx answer is good (contracts/v1.yaml).
func Probe(ctx context.Context, url string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	resp, err := probeClient.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode < 400
}
