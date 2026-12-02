// Package docker is CloudForge's small client of the Docker Engine API: plain HTTP over the daemon's Unix socket,
// with Go's standard library only (M1 plan: no SDK, no CLI). It has only the calls the deployer needs, and every
// container it starts gets ADR-0012's protections.
//
// The docker command is a client of the same API (https://docs.docker.com/reference/api/engine/): `docker ps`, for
// example, is GET /containers/json. Slice 4b's lab made these calls with curl --unix-socket.
package docker

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// version pins the API version, so that a daemon upgrade can't change the shape of its answers. 1.44 is Docker 25.
const version = "/v1.44"

// fallbackUser runs every app whose image doesn't name a user that is surely not root (ADR-0012).
const fallbackUser = "10001:10001"

// errNotFound marks a 404: the container or network doesn't exist.
var errNotFound = errors.New("not found")

// Client calls one Docker daemon. Create it with New.
type Client struct {
	http *http.Client
}

// New returns a client of the daemon that listens on socket, such as /var/run/docker.sock. It is like
// httpx.HTTPTransport(uds=socket) in Python: plain HTTP, sent through a Unix socket instead of a TCP connection.
func New(socket string) *Client {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}
	return &Client{&http.Client{Transport: &http.Transport{DialContext: dial}}}
}

// Auth is a registry login. The daemon, not the deployer, connects to the registry, so the login travels with the pull.
type Auth struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Server   string `json:"serveraddress"` // such as 127.0.0.1:5000
}

// Container is one row of GET /containers/json: the fields the deployer reads.
type Container struct {
	ID              string `json:"Id"`
	Labels          map[string]string
	State           string // created, running, restarting, exited, ...
	Status          string // for people, such as "Exited (1) 3 seconds ago"
	NetworkSettings struct {
		Networks map[string]struct{ IPAddress string } // by network name
	}
}

// Spec is the deployer's side of a container: what to run, where, and its share of the machine. Run adds the rest.
type Spec struct {
	Name    string // such as cf-d12
	Image   string // by digest, such as 127.0.0.1:5000/default/hello@sha256:...
	Network string // the only network it joins
	Env     []string
	Labels  map[string]string
	CPUs    float64
	Memory  int64 // bytes
	Pids    int64
}

// Pull fetches the image into the daemon, logged in to its registry with auth. The daemon streams its progress as
// JSON values, and a failure can come as one of them after a 200 status, so Pull reads them all.
func (c *Client) Pull(ctx context.Context, image string, auth Auth) error {
	login, err := json.Marshal(auth)
	if err != nil {
		return err
	}
	header := http.Header{"X-Registry-Auth": {base64.URLEncoding.EncodeToString(login)}}
	resp, err := c.do(ctx, http.MethodPost, "/images/create", url.Values{"fromImage": {image}}, nil, header)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	// A json.Decoder reads one JSON value after another from the stream, like json.loads on each line in Python.
	for stream := json.NewDecoder(resp.Body); ; {
		var progress struct {
			Error string `json:"error"`
		}
		if err := stream.Decode(&progress); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		if progress.Error != "" {
			return fmt.Errorf("pull %s: %s", image, progress.Error)
		}
	}
}

// Run creates the container and starts it, like `docker run --detach`, with ADR-0012's protections: no
// capabilities and no way to gain privileges, a read-only root filesystem with a small writable /tmp, CPU, memory
// and process limits, capped logs, and a user other than root. Docker restarts it when it stops, unless someone
// stopped it on purpose.
func (c *Client) Run(ctx context.Context, spec Spec) error {
	var image struct{ Config struct{ User string } }
	if err := c.call(ctx, http.MethodGet, "/images/"+spec.Image+"/json", nil, nil, &image); err != nil {
		return err
	}
	create := map[string]any{ // Docker's JSON, written as a map literal: Go's version of a Python dict
		"Image":  spec.Image,
		"Env":    spec.Env,
		"Labels": spec.Labels,
		"User":   appUser(image.Config.User),
		"HostConfig": map[string]any{
			"NetworkMode":    spec.Network,
			"CapDrop":        []string{"ALL"},
			"SecurityOpt":    []string{"no-new-privileges"},
			"ReadonlyRootfs": true,
			"Tmpfs":          map[string]string{"/tmp": "size=64m,noexec,nosuid,nodev"}, // counts toward Memory
			"NanoCpus":       int64(spec.CPUs * 1e9),
			"Memory":         spec.Memory,
			"PidsLimit":      spec.Pids,
			"LogConfig":      map[string]any{"Type": "json-file", "Config": map[string]string{"max-size": "10m", "max-file": "2"}},
			"RestartPolicy":  map[string]string{"Name": "unless-stopped"},
		},
	}
	if err := c.call(ctx, http.MethodPost, "/containers/create", url.Values{"name": {spec.Name}}, create, nil); err != nil {
		return err
	}
	return c.call(ctx, http.MethodPost, "/containers/"+spec.Name+"/start", nil, nil, nil)
}

// appUser is the uid:gid an app runs as: the image's own when both are numbers other than 0, such as "1000:1000".
// "1000" alone becomes "1000:1000", because Docker would add group 0, root's group [RAN]. A name, even "app", could
// be uid 0 in the image's own /etc/passwd, which the image's author controls: anything else runs as 10001:10001.
func appUser(imageUser string) string {
	uid, gid, found := strings.Cut(imageUser, ":") // like Python's str.partition(":")
	if !found {
		gid = uid
	}
	if positive(uid) && positive(gid) {
		return uid + ":" + gid
	}
	return fallbackUser
}

// positive tells whether s is a whole number above 0.
func positive(s string) bool {
	n, err := strconv.Atoi(s)
	return err == nil && n > 0
}

// Containers lists the containers that carry the label, running or not.
func (c *Client) Containers(ctx context.Context, label string) ([]Container, error) {
	filters, err := json.Marshal(map[string][]string{"label": {label}})
	if err != nil {
		return nil, err
	}
	var list []Container
	err = c.call(ctx, http.MethodGet, "/containers/json", url.Values{"all": {"true"}, "filters": {string(filters)}}, nil, &list)
	return list, err
}

// Remove stops and deletes a container. One that is gone already counts as removed.
func (c *Client) Remove(ctx context.Context, id string) error {
	err := c.call(ctx, http.MethodDelete, "/containers/"+id, url.Values{"force": {"true"}}, nil, nil)
	if errors.Is(err, errNotFound) {
		return nil
	}
	return err
}

// Networks returns the names of the networks that start with prefix.
func (c *Client) Networks(ctx context.Context, prefix string) ([]string, error) {
	filters, err := json.Marshal(map[string][]string{"name": {prefix}}) // the daemon matches any part of a name
	if err != nil {
		return nil, err
	}
	var list []struct{ Name string }
	if err := c.call(ctx, http.MethodGet, "/networks", url.Values{"filters": {string(filters)}}, nil, &list); err != nil {
		return nil, err
	}
	var names []string
	for _, network := range list {
		if strings.HasPrefix(network.Name, prefix) {
			names = append(names, network.Name)
		}
	}
	return names, nil
}

// CreateNetwork creates a bridge network with this subnet, such as 10.42.0.32/27 (ADR-0010).
func (c *Client) CreateNetwork(ctx context.Context, name, subnet string) error {
	ipam := map[string]any{"Config": []map[string]string{{"Subnet": subnet}}}
	return c.call(ctx, http.MethodPost, "/networks/create", nil, map[string]any{"Name": name, "IPAM": ipam}, nil)
}

// RemoveNetwork deletes a network. The daemon refuses while a container is attached to it.
func (c *Client) RemoveNetwork(ctx context.Context, name string) error {
	err := c.call(ctx, http.MethodDelete, "/networks/"+name, nil, nil, nil)
	if errors.Is(err, errNotFound) {
		return nil
	}
	return err
}

// AttachedNetworks returns the names of the networks the container has joined.
func (c *Client) AttachedNetworks(ctx context.Context, container string) ([]string, error) {
	var inspect struct {
		NetworkSettings struct{ Networks map[string]struct{} }
	}
	if err := c.call(ctx, http.MethodGet, "/containers/"+container+"/json", nil, nil, &inspect); err != nil {
		return nil, err
	}
	var names []string
	for name := range inspect.NetworkSettings.Networks {
		names = append(names, name)
	}
	return names, nil
}

// Connect makes a running container join a network, like `docker network connect`.
func (c *Client) Connect(ctx context.Context, network, container string) error {
	return c.call(ctx, http.MethodPost, "/networks/"+network+"/connect", nil, map[string]any{"Container": container}, nil)
}

// Disconnect makes a container leave a network.
func (c *Client) Disconnect(ctx context.Context, network, container string) error {
	body := map[string]any{"Container": container, "Force": true}
	return c.call(ctx, http.MethodPost, "/networks/"+network+"/disconnect", nil, body, nil)
}

// Exec runs cmd in a running container, like `docker exec`, and returns its exit code and output, stdout and
// stderr together. Without a terminal, the daemon puts an 8-byte header before each piece of output: the stream
// (1 stdout, 2 stderr), three zero bytes, and the piece's length. Exec removes them.
func (c *Client) Exec(ctx context.Context, container string, cmd []string) (int, string, error) {
	var created struct {
		ID string `json:"Id"`
	}
	body := map[string]any{"Cmd": cmd, "AttachStdout": true, "AttachStderr": true}
	if err := c.call(ctx, http.MethodPost, "/containers/"+container+"/exec", nil, body, &created); err != nil {
		return 0, "", err
	}
	resp, err := c.do(ctx, http.MethodPost, "/exec/"+created.ID+"/start", nil, map[string]any{"Detach": false}, nil)
	if err != nil {
		return 0, "", err
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16)) // ends when the command does
	resp.Body.Close()
	if err != nil {
		return 0, "", err
	}
	var output strings.Builder
	for len(raw) >= 8 {
		size := min(int(binary.BigEndian.Uint32(raw[4:8])), len(raw)-8)
		output.Write(raw[8 : 8+size])
		raw = raw[8+size:]
	}
	var done struct{ ExitCode int }
	err = c.call(ctx, http.MethodGet, "/exec/"+created.ID+"/json", nil, nil, &done)
	return done.ExitCode, output.String(), err
}

// Signal sends a signal to a container's main process, such as HUP, which makes Nginx reload its configuration.
func (c *Client) Signal(ctx context.Context, container, signal string) error {
	return c.call(ctx, http.MethodPost, "/containers/"+container+"/kill", url.Values{"signal": {signal}}, nil, nil)
}

// call sends one request, and decodes the JSON answer into out unless out is nil.
func (c *Client) call(ctx context.Context, method, path string, query url.Values, body, out any) error {
	resp, err := c.do(ctx, method, path, query, body, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// do sends one request, with body as JSON unless it is nil. An answer other than 2xx becomes an error that carries
// the daemon's message; a 404 wraps errNotFound. After a 2xx, the caller reads the answer and closes it.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, body any, header http.Header) (
	*http.Response, error,
) {
	payload := io.Reader(http.NoBody)
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload = bytes.NewReader(data)
	}
	target := "http://docker" + version + path // the host name is ignored: the transport always dials the socket
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, payload)
	if err != nil {
		return nil, err
	}
	for name, values := range header {
		req.Header[name] = values
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 300 {
		return resp, nil
	}
	defer resp.Body.Close()
	var refusal struct {
		Message string `json:"message"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&refusal) // best effort: the status says enough
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("docker %s %s: %w: %s", method, path, errNotFound, refusal.Message)
	}
	return nil, fmt.Errorf("docker %s %s: %s: %s", method, path, resp.Status, refusal.Message)
}
