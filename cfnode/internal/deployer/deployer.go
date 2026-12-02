// Package deployer runs one node's apps. Every 2 s it reads the node's desired state, makes Docker and Nginx match it,
// checks the apps' health and reports what it sees (ADR-0005): the control plane decides, the deployer acts and reports
// facts.
//
// It keeps nothing on disk. After a restart, the label on each container tells it which deployment the container
// runs, so it continues from what is there, like a Kubernetes controller.
package deployer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"cloudforge/cfnode/internal/api"
	"cloudforge/cfnode/internal/docker"
)

// Label marks the containers the deployer runs. Its value is the deployment's id.
const Label = "cloudforge.deployment"

const (
	interval      = 2 * time.Second   // a round, and a health check, every 2 s (contracts/v1.yaml)
	inARow        = 3                 // 3 good answers in a row make an app healthy; then 3 bad ones unhealthy
	startWindow   = 120 * time.Second // an app that isn't healthy by then is unhealthy
	networkPrefix = "cf-env-"         // the deployer's networks, one per environment (ADR-0010)
)

// API is the part of the node API that the deployer calls. *api.Client has these methods.
type API interface {
	Desired(ctx context.Context) (api.DesiredState, error)
	Observe(ctx context.Context, seen api.ObservedState) error
}

// Docker is the part of the Docker daemon that the deployer uses. *docker.Client has these methods.
type Docker interface {
	Networks(ctx context.Context, prefix string) ([]string, error)
	CreateNetwork(ctx context.Context, name, subnet string) error
	RemoveNetwork(ctx context.Context, name string) error
	Containers(ctx context.Context, label string) ([]docker.Container, error)
	Pull(ctx context.Context, image string, auth docker.Auth) error
	Run(ctx context.Context, spec docker.Spec) error
	Remove(ctx context.Context, id string) error
	AttachedNetworks(ctx context.Context, container string) ([]string, error)
	Connect(ctx context.Context, network, container string) error
	Disconnect(ctx context.Context, network, container string) error
	Exec(ctx context.Context, container string, cmd []string) (int, string, error)
	Signal(ctx context.Context, container, signal string) error
}

// Nginx is the node's proxy. Its configuration includes File, the routes file that the deployer writes (ADR-0010).
type Nginx struct {
	Container string // its container, such as cloudforge-nginx-1
	File      string // the routes file, as the deployer sees it, such as /routes/apps.conf
}

// Deployer makes one node match its desired state. Fill in its exported fields, then call Run.
type Deployer struct {
	API    API
	Docker Docker
	Login  docker.Auth                                // the registry login for pulls
	Probe  func(ctx context.Context, url string) bool // one health check: Probe, or a fake in tests
	Nginx  Nginx

	histories map[int64]*history // the health checks of each running deployment, by its id
	routed    []int64            // the deployments that the running Nginx configuration routes to
}

// Run does a round every 2 s until ctx is cancelled. A refused credential (401) stops it with an error. Any other
// failure is logged, and the next round tries again.
func (a *Deployer) Run(ctx context.Context) error {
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

// round reads the desired state, makes Docker and Nginx match it, checks health, and reports, in the contract's
// order.
func (a *Deployer) round(ctx context.Context) error {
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
	joined, err := a.Docker.AttachedNetworks(ctx, a.Nginx.Container)
	if err != nil {
		return err
	}
	for _, n := range desired.Networks {
		if !slices.Contains(networks, n.Name) {
			if err := a.Docker.CreateNetwork(ctx, n.Name, n.Subnet); err != nil {
				return err
			}
		}
		if !slices.Contains(joined, n.Name) { // Nginx reaches each environment's apps on its network (ADR-0010)
			if err := a.Docker.Connect(ctx, n.Name, a.Nginx.Container); err != nil {
				return err
			}
		}
	}
	containers, err := a.keepListed(ctx, desired.Deployments)
	if err != nil {
		return err
	}
	seen := api.ObservedState{Generation: desired.Generation, Deployments: []api.Observation{}}
	for _, d := range desired.Deployments {
		seen.Deployments = append(seen.Deployments, a.observe(ctx, d, containers[d.ID]))
	}
	seen.RoutedDeploymentIDs, seen.ProxyError = a.route(ctx, desired)
	for _, name := range networks {
		if !slices.ContainsFunc(desired.Networks, func(n api.Network) bool { return n.Name == name }) {
			a.removeNetwork(ctx, name, slices.Contains(joined, name))
		}
	}
	return a.API.Observe(ctx, seen)
}

// removeNetwork deletes a network that no environment lists, once Nginx has left it. The daemon refuses while an
// app's container is still attached; the next round tries again.
func (a *Deployer) removeNetwork(ctx context.Context, name string, joined bool) {
	var err error
	if joined {
		err = a.Docker.Disconnect(ctx, name, a.Nginx.Container)
	}
	if err == nil {
		err = a.Docker.RemoveNetwork(ctx, name)
	}
	if err != nil {
		slog.Debug("network kept", "network", name, "error", err)
	}
}

// hostChars are the only characters a hostname may have in the routes file: none of them can end a map line or
// start a directive. The control plane checks hostnames too (the domain table); this is the second check.
var hostChars = regexp.MustCompile(`^[a-z0-9.-]+$`)

// route gives Nginx the desired routes, when they changed. It returns the deployments that Nginx routes to after
// this round, and the output of a failed `nginx -t`, after which the old routes stay in place (ADR-0010).
func (a *Deployer) route(ctx context.Context, desired api.DesiredState) ([]int64, *string) {
	ports := map[int64]int{}
	for _, d := range desired.Deployments {
		ports[d.ID] = d.Port
	}
	routed := []int64{}
	text := "# Written by the CloudForge deployer: hostname, then container:port (infrastructure/nginx/apps.conf).\n"
	for _, r := range desired.Routes {
		if port, ok := ports[r.DeploymentID]; ok && hostChars.MatchString(r.Hostname) {
			text += fmt.Sprintf("%s cf-d%d:%d;\n", r.Hostname, r.DeploymentID, port)
			routed = append(routed, r.DeploymentID)
		}
	}
	old, err := os.ReadFile(a.Nginx.File)
	if err == nil && string(old) == text {
		a.routed = routed
		return routed, nil // in place already
	}
	if err := a.reload(ctx, text, old); err != nil {
		slog.Warn("routes not applied", "error", err)
		message := err.Error()
		return append([]int64{}, a.routed...), &message
	}
	a.routed = routed
	return routed, nil
}

// reload writes the routes file, has Nginx test its whole configuration, and reloads it. If the test fails, it
// puts the old file back (none, when old is nil), so that a later reload or restart can't pick up the bad one.
func (a *Deployer) reload(ctx context.Context, text string, old []byte) error {
	if err := os.WriteFile(a.Nginx.File, []byte(text), 0o644); err != nil {
		return err
	}
	code, output, err := a.Docker.Exec(ctx, a.Nginx.Container, []string{"nginx", "-t"})
	if err == nil && code != 0 {
		err = errors.New(strings.TrimSpace(output))
	}
	if err != nil {
		if old == nil {
			os.Remove(a.Nginx.File)
		} else {
			os.WriteFile(a.Nginx.File, old, 0o644)
		}
		return err
	}
	// HUP: Nginx starts new workers with the new routes, and the old ones finish the requests they have.
	return a.Docker.Signal(ctx, a.Nginx.Container, "HUP")
}

// keepListed removes the labeled containers that no deployment lists, and returns the others by deployment id.
func (a *Deployer) keepListed(ctx context.Context, listed []api.Deployment) (map[int64]docker.Container, error) {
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
func (a *Deployer) observe(ctx context.Context, d api.Deployment, c docker.Container) api.Observation {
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
	if h == nil { // the deployer restarted while the container ran: its checks start over
		h = &history{since: time.Now()}
		a.histories[d.ID] = h
	}
	ip := c.NetworkSettings.Networks[d.Network].IPAddress
	h.record(a.Probe(ctx, fmt.Sprintf("http://%s:%d%s", ip, d.Port, d.HealthPath)))
	return api.Observation{ID: d.ID, Health: h.health(time.Now())}
}

// start pulls the deployment's image by digest, and runs it as cf-d<id> with PORT set.
func (a *Deployer) start(ctx context.Context, d api.Deployment) error {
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

// history holds one container's health checks since the deployer started it, or first saw it running.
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
// the deployer, which runs as root on the host's network, to any address. Each check opens a new connection.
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
