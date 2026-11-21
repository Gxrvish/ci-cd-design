package agent

// Tests with a fake API and a fake Docker daemon. The one that needs time runs in a synctest bubble, whose fake
// clock jumps ahead when every goroutine waits.

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"cloudforge/cfnode/internal/api"
	"cloudforge/cfnode/internal/docker"
)

// fakeAPI hands out one desired state and records the reports.
type fakeAPI struct {
	desired api.DesiredState
	fail    func() error // when it returns an error, Desired returns that error instead
	reports []api.ObservedState
}

func (f *fakeAPI) Desired(context.Context) (api.DesiredState, error) {
	if f.fail != nil {
		if err := f.fail(); err != nil {
			return api.DesiredState{}, err
		}
	}
	return f.desired, nil
}

func (f *fakeAPI) Observe(_ context.Context, seen api.ObservedState) error {
	f.reports = append(f.reports, seen)
	return nil
}

// fakeDocker keeps networks and containers in maps. A container it runs is running at 10.42.0.34.
type fakeDocker struct {
	networks   map[string]string           // name: subnet
	containers map[string]docker.Container // by id
	started    []docker.Spec
	pullErr    error
}

func (f *fakeDocker) Networks(context.Context, string) ([]string, error) {
	var names []string
	for name := range f.networks {
		names = append(names, name)
	}
	return names, nil
}

func (f *fakeDocker) CreateNetwork(_ context.Context, name, subnet string) error {
	f.networks[name] = subnet
	return nil
}

func (f *fakeDocker) RemoveNetwork(_ context.Context, name string) error {
	for _, c := range f.containers {
		if _, attached := c.NetworkSettings.Networks[name]; attached {
			return errors.New("network has active endpoints")
		}
	}
	delete(f.networks, name)
	return nil
}

func (f *fakeDocker) Containers(context.Context, string) ([]docker.Container, error) {
	var list []docker.Container
	for _, c := range f.containers {
		list = append(list, c)
	}
	return list, nil
}

func (f *fakeDocker) Pull(context.Context, string, docker.Auth) error { return f.pullErr }

func (f *fakeDocker) Run(_ context.Context, spec docker.Spec) error {
	f.started = append(f.started, spec)
	c := docker.Container{ID: spec.Name, Labels: spec.Labels, State: "running"}
	c.NetworkSettings.Networks = map[string]struct{ IPAddress string }{spec.Network: {IPAddress: "10.42.0.34"}}
	f.containers[c.ID] = c
	return nil
}

func (f *fakeDocker) Remove(_ context.Context, id string) error {
	delete(f.containers, id)
	return nil
}

// running is a container of deployment id, on network, as Docker lists it.
func running(id int64, network string) docker.Container {
	c := docker.Container{ID: fmt.Sprintf("cf-d%d", id), Labels: map[string]string{Label: fmt.Sprint(id)}, State: "running"}
	c.NetworkSettings.Networks = map[string]struct{ IPAddress string }{network: {}}
	return c
}

var deployment1 = api.Deployment{
	ID: 1, Image: "127.0.0.1:5000/default/hello@sha256:ab", Network: "cf-env-1", Port: 8080, HealthPath: "/",
	Limits: api.Limits{CPUs: 1, MemoryBytes: 512 << 20, Pids: 256},
}

// newAgent is an agent whose desired state is deployment 1 on cf-env-1, at generation 4.
func newAgent() (*Agent, *fakeAPI, *fakeDocker) {
	desired := api.DesiredState{Generation: 4, Networks: []api.Network{{Name: "cf-env-1", Subnet: "10.42.0.32/27"}},
		Deployments: []api.Deployment{deployment1}}
	control := &fakeAPI{desired: desired}
	daemon := &fakeDocker{networks: map[string]string{}, containers: map[string]docker.Container{}}
	return &Agent{API: control, Docker: daemon}, control, daemon
}

func TestARoundRunsWhatIsListedAndRemovesTheRest(t *testing.T) {
	a, control, daemon := newAgent()
	daemon.networks["cf-env-9"] = "10.42.1.32/27"
	daemon.containers["cf-d9"] = running(9, "cf-env-9") // a deployment that is no longer listed

	if err := a.round(t.Context()); err != nil {
		t.Fatal(err)
	}

	wantSpec := docker.Spec{Name: "cf-d1", Image: deployment1.Image, Network: "cf-env-1", Env: []string{"PORT=8080"},
		Labels: map[string]string{Label: "1"}, CPUs: 1, Memory: 512 << 20, Pids: 256}
	if !reflect.DeepEqual(daemon.started, []docker.Spec{wantSpec}) {
		t.Errorf("started %+v; want %+v", daemon.started, wantSpec)
	}
	if want := map[string]string{"cf-env-1": "10.42.0.32/27"}; !reflect.DeepEqual(daemon.networks, want) {
		t.Errorf("networks %v; want %v: cf-env-9 goes once its container is gone", daemon.networks, want)
	}
	if _, ok := daemon.containers["cf-d9"]; ok {
		t.Error("cf-d9 still runs; want it removed")
	}
	want := api.ObservedState{Generation: 4, Deployments: []api.Observation{{ID: 1, Health: "starting"}},
		RoutedDeploymentIDs: []int64{}}
	if !reflect.DeepEqual(control.reports, []api.ObservedState{want}) {
		t.Errorf("reported %+v; want %+v", control.reports, want)
	}
}

func TestFailuresToStartOrToKeepRunningAreReportedAsExited(t *testing.T) {
	a, control, daemon := newAgent()
	daemon.pullErr = errors.New("manifest unknown")

	a.round(t.Context())
	daemon.pullErr = nil
	daemon.containers["cf-d1"] = docker.Container{ID: "cf-d1", Labels: map[string]string{Label: "1"}, State: "exited",
		Status: "Exited (1) 2 seconds ago"}
	a.round(t.Context())

	got := []api.Observation{control.reports[0].Deployments[0], control.reports[1].Deployments[0]}
	want := []api.Observation{{ID: 1, Health: "exited", Detail: "manifest unknown"},
		{ID: 1, Health: "exited", Detail: "Exited (1) 2 seconds ago"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("observed %+v; want %+v", got, want)
	}
}

func TestRunGoesOnAfterFailuresAndStopsOnARefusedCredential(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, control, _ := newAgent()
		start := time.Now()
		control.fail = func() error {
			if time.Since(start) > 5*time.Second {
				return fmt.Errorf("GET: %w", api.ErrUnauthorized)
			}
			return errors.New("502 Bad Gateway") // the API restarts, say
		}

		ctx, cancel := context.WithTimeout(t.Context(), time.Minute) // if 401 doesn't stop it, fail instead of hanging
		defer cancel()

		err := a.Run(ctx)

		// Rounds at 0, 2, 4 and 6 s: the one at 6 s meets the refusal.
		if !errors.Is(err, api.ErrUnauthorized) || time.Since(start) != 6*time.Second {
			t.Errorf("Run returned %v after %v; want ErrUnauthorized after 6 s", err, time.Since(start))
		}
	})
}
