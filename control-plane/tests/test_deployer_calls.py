"""Calls a deployer makes with its node credential, and the deployments they move (cloudforge/deployments.py).

Each test starts from an empty database, so the first environment and deployment both have id 1.
"""

from tests.calls import DIGEST, SHA, bearer, create_project, node_token, register_node, register_runner, runner_token

DESIRED = "/v1/nodes/me/desired"


def build(client, runner, queue=True):
    """Queues a build of the project `hello`, and lets `runner` build it: success, which deploys it (D1)."""
    if queue:
        client.post("/api/projects/hello/builds", json={"commit_sha": SHA})
    job = client.post("/v1/jobs/claim", headers=runner).json()
    client.post(
        f"/v1/jobs/{job['job_id']}/attempts/{job['attempt']}/complete",
        json={"result": "succeeded", "image_digest": DIGEST},
        headers=bearer(job["job_token"]),
    )


def deployed(client):
    """A node and a runner, after the runner built the new project `hello`: deployment 1 is pending on the node."""
    create_project(client)
    node, runner = register_node(client), register_runner(client)
    build(client, runner)
    return node, runner


def report(client, node, generation, health, detail=None, deployment_id=1):
    """The deployer of `node` reports a deployment's health, as seen at this generation of its desired state."""
    body = {
        "generation": generation,
        "deployments": [{"id": deployment_id, "health": health, "detail": detail}],
        "routed_deployment_ids": [],
        "proxy_error": None,
    }
    assert client.post("/v1/nodes/me/observed", json=body, headers=node).status_code == 200


def states(owner):
    return owner.execute("SELECT id, state, reason FROM deployment ORDER BY id").fetchall()


def test_a_token_registers_one_node(client):
    token = node_token(client)

    assert client.post("/v1/nodes/register", json={"name": "n1"}, headers=bearer(token)).status_code == 201
    assert client.post("/v1/nodes/register", json={"name": "n2"}, headers=bearer(token)).status_code == 401  # spent
    for taken_name_or_runner_token, status in ((node_token(client), 400), (runner_token(client), 401)):
        response = client.post("/v1/nodes/register", json={"name": "n1"}, headers=bearer(taken_name_or_runner_token))
        assert response.status_code == status
    assert client.get(DESIRED, headers=bearer("unknown")).status_code == 401


def test_a_revoked_node_is_refused(client, owner):
    node = register_node(client)
    owner.execute("UPDATE node SET revoked_at = now()")

    assert client.get(DESIRED, headers=node).status_code == 401


def test_a_new_node_has_nothing_to_run(client):
    assert client.get(DESIRED, headers=register_node(client)).json() == {
        "generation": 0,
        "networks": [],
        "deployments": [],
        "routes": [],
    }


def test_a_succeeded_build_runs_on_the_node_and_gets_its_route_once_healthy(client):
    node, _ = deployed(client)
    desired = client.get(DESIRED, headers=node).json()

    assert desired == {
        "generation": 1,
        "networks": [{"name": "cf-env-1", "subnet": "10.42.0.32/27"}],
        "deployments": [
            {
                "id": 1,
                "image": f"127.0.0.1:5000/default/hello@{DIGEST}",
                "network": "cf-env-1",
                "port": 8080,
                "health_path": "/",
                "limits": {"cpus": 1.0, "memory_bytes": 512 * 1024 * 1024, "pids": 256},
                "env": [],
            }
        ],
        "routes": [],  # pending: no traffic until it is healthy
    }

    report(client, node, 1, "healthy")

    live = client.get(DESIRED, headers=node).json()
    assert (live["generation"], live["routes"]) == (2, [{"hostname": "hello.cloudforge.localhost", "deployment_id": 1}])


def test_a_newer_build_cancels_a_pending_app_or_stops_the_live_one(client, owner):
    node, runner = deployed(client)
    build(client, runner)  # 2 replaces 1 before 1 is healthy: 1 is cancelled (D6)
    report(client, node, 2, "healthy", deployment_id=2)  # 2 goes live
    build(client, runner)  # 3 replaces the live 2

    assert states(owner) == [(1, "cancelled", None), (2, "stopped", None), (3, "pending", None)]
    desired = client.get(DESIRED, headers=node).json()
    assert ([d["id"] for d in desired["deployments"]], desired["routes"]) == ([3], [])  # stop old, start new


def test_a_failed_health_check_fails_the_deployment(client, owner):
    node, _ = deployed(client)

    report(client, node, 0, "exited", "exit code 1")  # from any generation

    assert states(owner) == [(1, "failed", "exited: exit code 1")]
    assert client.get(DESIRED, headers=node).json()["deployments"] == []


def test_reports_for_an_older_generation_or_another_node_change_nothing(client, owner):
    node, _ = deployed(client)

    report(client, node, 0, "healthy")  # the deployer hadn't seen generation 1 yet
    report(client, register_node(client, "n2"), 1, "unhealthy")  # deployment 1 isn't on n2

    assert states(owner) == [(1, "pending", None)]


def test_nothing_deploys_without_a_node_or_from_an_untrusted_build(client, owner):
    create_project(client)
    build(client, register_runner(client))  # no node yet
    register_node(client)
    client.post("/api/projects/hello/builds", json={"commit_sha": SHA})
    owner.execute("UPDATE build SET trusted = false WHERE state = 'queued'")  # a fork's build, as from M7 (ADR-0013)
    build(client, register_runner(client, pool="untrusted"), queue=False)

    assert owner.execute("SELECT trusted, state FROM build ORDER BY id").fetchall() == [
        (True, "succeeded"),
        (False, "succeeded"),
    ]
    assert states(owner) == []
