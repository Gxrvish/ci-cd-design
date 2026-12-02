package docker

// Tests against a fake daemon: an HTTP server on a Unix socket, which records what the client sends.

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// fakeDaemon serves handler on a Unix socket, as dockerd does, and returns a Client of it.
func fakeDaemon(t *testing.T, handler http.HandlerFunc) *Client {
	socket := filepath.Join(t.TempDir(), "docker.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(handler)
	server.Listener.Close()
	server.Listener = listener
	server.Start()
	t.Cleanup(server.Close)
	return New(socket)
}

// decode turns a JSON text into Go values (maps, lists, strings, float64), to compare with reflect.DeepEqual.
func decode(t *testing.T, text string) any {
	var value any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestRunStartsTheContainerWithADR0012sProtections(t *testing.T) {
	var calls []string
	var create any
	docker := fakeDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		switch {
		case strings.HasPrefix(r.URL.Path, "/v1.44/images/"):
			io.WriteString(w, `{"Config": {"User": ""}}`) // no USER in the Dockerfile: root
		case r.URL.Path == "/v1.44/containers/create":
			json.NewDecoder(r.Body).Decode(&create)
			io.WriteString(w, `{"Id": "abc"}`)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	spec := Spec{
		Name: "cf-d7", Image: "127.0.0.1:5000/org/app@sha256:ab", Network: "cf-env-3", Env: []string{"PORT=8080"},
		Labels: map[string]string{"cloudforge.deployment": "7"}, CPUs: 0.5, Memory: 256 << 20, Pids: 128,
	}

	if err := docker.Run(t.Context(), spec); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"GET /v1.44/images/127.0.0.1:5000/org/app@sha256:ab/json",
		"POST /v1.44/containers/create?name=cf-d7",
		"POST /v1.44/containers/cf-d7/start",
	}
	if !slices.Equal(calls, want) {
		t.Errorf("calls %q; want %q", calls, want)
	}
	wantCreate := decode(t, `{
		"Image": "127.0.0.1:5000/org/app@sha256:ab", "Env": ["PORT=8080"], "Labels": {"cloudforge.deployment": "7"},
		"User": "10001:10001",
		"HostConfig": {
			"NetworkMode": "cf-env-3", "CapDrop": ["ALL"], "SecurityOpt": ["no-new-privileges"], "ReadonlyRootfs": true,
			"Tmpfs": {"/tmp": "size=64m,noexec,nosuid,nodev"}, "NanoCpus": 500000000, "Memory": 268435456,
			"PidsLimit": 128, "LogConfig": {"Type": "json-file", "Config": {"max-size": "10m", "max-file": "2"}},
			"RestartPolicy": {"Name": "unless-stopped"}
		}
	}`)
	if !reflect.DeepEqual(create, wantCreate) {
		t.Errorf("created %v;\nwant %v", create, wantCreate)
	}
}

func TestAppsNeverRunAsRoot(t *testing.T) {
	for imageUser, want := range map[string]string{
		"": fallbackUser, "root": fallbackUser, "0": fallbackUser, "0:0": fallbackUser,
		"app":    fallbackUser, // a name could be uid 0 in the image's own /etc/passwd
		"1000:0": fallbackUser, // root's group
		"1000":   "1000:1000", "1000:1000": "1000:1000",
	} {
		if got := appUser(imageUser); got != want {
			t.Errorf("appUser(%q) = %q; want %q", imageUser, got, want)
		}
	}
}

func TestPullSendsTheLoginAndFailsOnAnErrorInTheStream(t *testing.T) {
	var login Auth
	docker := fakeDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		decoded, _ := base64.URLEncoding.DecodeString(r.Header.Get("X-Registry-Auth"))
		json.Unmarshal(decoded, &login)
		io.WriteString(w, "{\"status\": \"Pulling from org/app\"}\n{\"error\": \"manifest unknown\"}\n") // after a 200
	})
	auth := Auth{Username: "deployer", Password: "secret", Server: "127.0.0.1:5000"}

	err := docker.Pull(t.Context(), "127.0.0.1:5000/org/app@sha256:ab", auth)

	if err == nil || !strings.Contains(err.Error(), "manifest unknown") {
		t.Errorf("Pull returned %v; want the error in the stream", err)
	}
	if login != auth {
		t.Errorf("the daemon got the login %+v; want %+v", login, auth)
	}
}

func TestListingByLabelAndRemovingWhatIsGone(t *testing.T) {
	docker := fakeDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.RawQuery == "all=true&filters=%7B%22label%22%3A%5B%22cloudforge.deployment%22%5D%7D": // stopped ones too
			io.WriteString(w, `[{"Id": "abc", "Labels": {"cloudforge.deployment": "7"}, "State": "running",
				"NetworkSettings": {"Networks": {"cf-env-3": {"IPAddress": "10.42.0.98"}}}}]`)
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"message": "No such container: abc"}`)
		default:
			w.WriteHeader(http.StatusConflict)
			io.WriteString(w, `{"message": "network with name cf-env-3 already exists"}`)
		}
	})

	list, err := docker.Containers(t.Context(), "cloudforge.deployment")
	if err != nil || len(list) != 1 || list[0].NetworkSettings.Networks["cf-env-3"].IPAddress != "10.42.0.98" {
		t.Fatalf("Containers = %+v, %v; want container abc at 10.42.0.98", list, err)
	}
	if err := docker.Remove(t.Context(), "abc"); err != nil {
		t.Errorf("Remove of a container that is gone returned %v; want nil", err)
	}
	if err := docker.CreateNetwork(t.Context(), "cf-env-3", "10.42.0.96/27"); err == nil ||
		!strings.Contains(err.Error(), "already exists") {
		t.Errorf("CreateNetwork returned %v; want an error with the daemon's message", err)
	}
}

func TestExecReturnsTheExitCodeAndTheOutputWithoutFrameHeaders(t *testing.T) {
	var calls []string
	docker := fakeDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch r.URL.Path {
		case "/v1.44/containers/nginx/exec":
			io.WriteString(w, `{"Id": "e1"}`)
		case "/v1.44/exec/e1/start": // stderr: two pieces, each behind its header
			for _, piece := range []string{"nginx: [emerg] unexpected \";\"", " in /etc/nginx/routes/apps.conf:2\n"} {
				w.Write(append([]byte{2, 0, 0, 0, 0, 0, 0, byte(len(piece))}, piece...))
			}
		default:
			io.WriteString(w, `{"ExitCode": 1}`)
		}
	})

	code, output, err := docker.Exec(t.Context(), "nginx", []string{"nginx", "-t"})

	want := "nginx: [emerg] unexpected \";\" in /etc/nginx/routes/apps.conf:2\n"
	if err != nil || code != 1 || output != want {
		t.Errorf("Exec = %d, %q, %v; want 1, %q", code, output, err, want)
	}
	if len(calls) != 3 || calls[2] != "GET /v1.44/exec/e1/json" {
		t.Errorf("calls %q; want create, start, then the exit code", calls)
	}
}
