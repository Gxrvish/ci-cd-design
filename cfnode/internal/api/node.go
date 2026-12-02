package api

import (
	"context"
	"net/http"
)

// DesiredState is what should run on this node, as GET /v1/nodes/me/desired returns it (ADR-0005).
type DesiredState struct {
	Generation  int64        `json:"generation"` // +1 at each change; a report names the one it answers
	Networks    []Network    `json:"networks"`
	Deployments []Deployment `json:"deployments"`
	Routes      []Route      `json:"routes"`
}

// Network is one environment's Docker network, such as cf-env-3 with the subnet 10.42.0.96/27 (ADR-0010).
type Network struct {
	Name   string `json:"name"`
	Subnet string `json:"subnet"`
}

// Deployment is one container to run.
type Deployment struct {
	ID         int64    `json:"id"`
	Image      string   `json:"image"` // by digest, such as 127.0.0.1:5000/default/hello@sha256:...
	Network    string   `json:"network"`
	Port       int      `json:"port"` // the app listens here; the deployer sets PORT
	HealthPath string   `json:"health_path"`
	Limits     Limits   `json:"limits"`
	Env        []Secret `json:"env"` // runtime variables, from M4 (ADR-0007)
}

// Limits is a container's share of the node (ADR-0012).
type Limits struct {
	CPUs        float64 `json:"cpus"`
	MemoryBytes int64   `json:"memory_bytes"`
	Pids        int64   `json:"pids"`
}

// Route sends a hostname's traffic to a live deployment.
type Route struct {
	Hostname     string `json:"hostname"`
	DeploymentID int64  `json:"deployment_id"`
}

// ObservedState is the body of POST /v1/nodes/me/observed: facts, not decisions. Its lists must not be nil: Go
// sends a nil slice as null, which the API refuses.
type ObservedState struct {
	Generation          int64         `json:"generation"`
	Deployments         []Observation `json:"deployments"`
	RoutedDeploymentIDs []int64       `json:"routed_deployment_ids"`
	ProxyError          *string       `json:"proxy_error"` // nil: the last Nginx reload worked
}

// Observation is one deployment's container, as the deployer sees it.
type Observation struct {
	ID     int64  `json:"id"`
	Health string `json:"health"`           // starting, healthy, unhealthy or exited
	Detail string `json:"detail,omitempty"` // why it exited, or failed to start
}

// RegisterNode trades a one-time node registration token for the credential of a new node, named name.
func (c *Client) RegisterNode(ctx context.Context, token, name string) (Credential, error) {
	var credential Credential
	_, err := c.send(ctx, http.MethodPost, "/v1/nodes/register", token, map[string]string{"name": name}, &credential)
	return credential, err
}

// Desired reads the desired state of the node whose credential the client holds.
func (c *Client) Desired(ctx context.Context) (DesiredState, error) {
	var desired DesiredState
	_, err := c.send(ctx, http.MethodGet, "/v1/nodes/me/desired", c.Credential, nil, &desired)
	return desired, err
}

// Observe reports what runs on the node.
func (c *Client) Observe(ctx context.Context, seen ObservedState) error {
	_, err := c.send(ctx, http.MethodPost, "/v1/nodes/me/observed", c.Credential, seen, nil)
	return err
}
