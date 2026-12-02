"""Deployments, the M1 part: a succeeded build replaces its environment's app, and deployer reports move it on.

The control plane owns the state (ADR-0005). It writes what each node should run, the node's desired state, and
the node's deployer makes Docker and Nginx match, then reports what it sees. Each change to a node's desired state adds
1 to the node's generation, so that a report can say which version it answers.

M1 takes ADR-0005's shortcut, stop old then start new: a new deployment stops its environment's live one at once,
so the app is down until the new one passes its health checks. Blue-green, the grace period and the Worker's
timeouts arrive in M2 and M6 (docs/stubs.md).
"""

import os
from dataclasses import asdict, dataclass, field
from typing import Literal

from psycopg import AsyncConnection
from pydantic import BaseModel, Field

from cloudforge.db import fetch_all, fetch_one

PULL_REGISTRY = os.environ["CF_PULL_REGISTRY"]  # the registry, as the nodes' Docker daemons pull from it
APP_NETWORKS = os.environ["CF_APP_NETWORKS"]  # environment networks take their /27 subnets from here (ADR-0010)
APP_PORT = 8080  # M1: every app listens on $PORT = 8080, and answers its health checks at / (docs/stubs.md)
HEALTH_PATH = "/"


@dataclass
class Limits:
    """An app container's share of its node (ADR-0012)."""

    cpus: float
    memory_bytes: int
    pids: int


PRODUCTION_LIMITS = Limits(cpus=1.0, memory_bytes=512 * 1024 * 1024, pids=256)  # ADR-0013; other branch types: M7


@dataclass
class DeploymentSpec:
    """One container to run: its image, pulled by digest, its environment's network, and how to check it."""

    id: int
    image: str
    network: str
    port: int = APP_PORT
    health_path: str = HEALTH_PATH
    limits: Limits = field(default_factory=lambda: PRODUCTION_LIMITS)
    env: list[dict[str, str]] = field(default_factory=list)  # runtime variables arrive in M4 (ADR-0007)


@dataclass
class Network:
    """A Docker network for one environment's containers, which Nginx joins too (ADR-0010)."""

    name: str
    subnet: str


@dataclass
class Route:
    """Traffic for this hostname goes to this live deployment."""

    hostname: str
    deployment_id: int


@dataclass
class DesiredState:
    """What should run on one node, and where traffic goes (contracts/v1.yaml)."""

    generation: int
    networks: list[Network]
    deployments: list[DeploymentSpec]
    routes: list[Route]


class Observation(BaseModel):
    """One deployment's container, as the deployer sees it."""

    id: int
    health: Literal["starting", "healthy", "unhealthy", "exited"]
    detail: str | None = None  # why it exited or failed its checks


class ObservedState(BaseModel):
    """Body of POST /v1/nodes/me/observed: facts, not decisions (state-machines.md rule 1)."""

    generation: int = Field(ge=0)  # the newest desired generation the deployer has put in place
    deployments: list[Observation]
    routed_deployment_ids: list[int]  # unused until M2's grace period needs it (docs/stubs.md)
    proxy_error: str | None  # unused until the dashboard shows it (M6); the deployer logs it too


@dataclass
class Target:
    """Where a build deploys to: its environment, and that environment's node (None: no node has registered)."""

    environment_id: int
    node_id: int | None


async def deploy(conn: AsyncConnection, build_id: int) -> None:
    """D1, inside the caller's transaction: deploy a build that has just succeeded.

    Stop old, start new (the M1 shortcut): the environment's live deployment stops at once (D4, then D5 with no
    grace period), an older pending one is cancelled (D6), and the new one stays pending until the deployer reports its
    health (D2 or D3). Nothing deploys for a development environment, for an untrusted build (ADR-0013), or before
    a node has registered.
    """
    # The environment's node and network are chosen at its first deployment, and kept.
    # ponytail: the node is the one whose deployer polled last, fine with one node; placement arrives in M9.
    # ponytail: the /27 is numbered by the environment's id, so a /16 holds 2047 environments; an allocator that
    # reuses the subnets of archived environments arrives with previews (M7).
    target = await fetch_one(
        conn,
        Target,
        """
        UPDATE environment e
        SET node_id = coalesce(e.node_id, (SELECT id FROM node WHERE revoked_at IS NULL
                                           ORDER BY last_seen_at DESC NULLS LAST, id LIMIT 1)),
            network_subnet = coalesce(e.network_subnet, set_masklen(%(networks)s::inet + 32 * e.id, 27)::cidr)
        FROM build b
        WHERE b.id = %(build_id)s AND e.id = b.environment_id AND b.trusted AND e.kind <> 'development'
        RETURNING e.id AS environment_id, e.node_id
        """,
        {"build_id": build_id, "networks": APP_NETWORKS},
    )
    if target is None or target.node_id is None:
        return
    params = asdict(target) | {"build_id": build_id}
    # The node's row lock first: a report of its deployer (record_report) waits until this commits, or the other way
    # round, so the two never decide about the same deployments at once.
    await conn.execute("UPDATE node SET desired_generation = desired_generation + 1 WHERE id = %(node_id)s", params)
    await conn.execute(
        "UPDATE deployment SET state = 'draining' WHERE environment_id = %(environment_id)s AND state = 'live'", params
    )
    await conn.execute(
        """
        UPDATE deployment
        SET state = CASE state WHEN 'draining' THEN 'stopped' ELSE 'cancelled' END, finished_at = now()
        WHERE environment_id = %(environment_id)s AND state IN ('draining', 'pending')
        """,
        params,
    )
    # The composite foreign key checks D1's guard: this build succeeded, with this digest, for this environment.
    await conn.execute(
        """
        INSERT INTO deployment (environment_id, build_id, image_digest, node_id, state, trigger)
        SELECT environment_id, id, image_digest, %(node_id)s, 'pending', 'auto' FROM build WHERE id = %(build_id)s
        """,
        params,
    )


async def desired_state(conn: AsyncConnection, node_id: int) -> DesiredState:
    """The node's desired state: its deployments pending, live or draining, their networks, and the live ones' routes.

    One snapshot (REPEATABLE READ) for all four reads, so the generation always matches the contents.
    """
    params = {"node_id": node_id, "registry": PULL_REGISTRY}
    async with conn.transaction():
        await conn.execute("SET TRANSACTION ISOLATION LEVEL REPEATABLE READ")
        cursor = await conn.execute("SELECT desired_generation FROM node WHERE id = %(node_id)s", params)
        (generation,) = await cursor.fetchone()
        deployments = await fetch_all(
            conn,
            DeploymentSpec,
            """
            SELECT d.id, %(registry)s || '/' || o.slug || '/' || p.slug || '@' || d.image_digest AS image,
                   'cf-env-' || d.environment_id AS network
            FROM deployment d JOIN environment e ON e.id = d.environment_id JOIN project p ON p.id = e.project_id
                 JOIN organization o ON o.id = p.organization_id
            WHERE d.node_id = %(node_id)s AND d.state IN ('pending', 'live', 'draining')
            ORDER BY d.id
            """,
            params,
        )
        networks = await fetch_all(
            conn,
            Network,
            """
            SELECT DISTINCT 'cf-env-' || e.id AS name, e.network_subnet::text AS subnet
            FROM deployment d JOIN environment e ON e.id = d.environment_id
            WHERE d.node_id = %(node_id)s AND d.state IN ('pending', 'live', 'draining')
            ORDER BY name
            """,
            params,
        )
        routes = await fetch_all(
            conn,
            Route,
            """
            SELECT m.hostname, d.id AS deployment_id
            FROM deployment d JOIN domain m ON m.environment_id = d.environment_id
            WHERE d.node_id = %(node_id)s AND d.state = 'live' AND (m.kind = 'generated' OR m.verified_at IS NOT NULL)
            ORDER BY m.hostname
            """,
            params,
        )
    return DesiredState(generation, networks, deployments, routes)


async def record_report(conn: AsyncConnection, node_id: int, report: ObservedState) -> None:
    """D2 and D3: what a deployer's report decides for its node's pending deployments.

    A pending deployment reported healthy goes live (D2), but only from a report for the current generation: an
    older report may describe containers that no longer match the desired state. One reported unhealthy or exited
    fails (D3), from any report. Reports about deployments of other nodes change nothing.
    """
    seen = report.deployments
    params = {
        "node_id": node_id,
        "ids": [o.id for o in seen],
        "healths": [o.health for o in seen],
        "details": [o.detail for o in seen],
    }
    async with conn.transaction():
        # The same row lock as in deploy: this report and a D1 on this node never interleave.
        cursor = await conn.execute(
            "SELECT desired_generation FROM node WHERE id = %(node_id)s FOR NO KEY UPDATE", params
        )
        (generation,) = await cursor.fetchone()
        # unnest turns the three lists into rows of (id, health, detail), like Python's zip().
        cursor = await conn.execute(
            """
            UPDATE deployment d
            SET state = CASE r.health WHEN 'healthy' THEN 'live' ELSE 'failed' END,
                reason = CASE r.health WHEN 'healthy' THEN NULL ELSE concat_ws(': ', r.health, r.detail) END,
                finished_at = CASE r.health WHEN 'healthy' THEN NULL ELSE now() END
            FROM unnest(%(ids)s::bigint[], %(healths)s::text[], %(details)s::text[]) AS r(id, health, detail)
            WHERE d.id = r.id AND d.node_id = %(node_id)s AND d.state = 'pending'
              AND (r.health IN ('unhealthy', 'exited') OR (r.health = 'healthy' AND %(current)s))
            """,
            params | {"current": report.generation == generation},
        )
        if cursor.rowcount:  # a route appears (D2), or a container goes (D3): the desired state changed
            await conn.execute(
                "UPDATE node SET desired_generation = desired_generation + 1 WHERE id = %(node_id)s", params
            )
