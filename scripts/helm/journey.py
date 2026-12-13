"""Run inside the disposable client pod. Never print credentials or API bodies."""
import http.cookiejar
import json
import os
import secrets
import socket
import ssl
import sys
import time
import urllib.request
import uuid
from pathlib import Path

origin = "https://almanac.almanac.svc"
client = urllib.request.build_opener(
    urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()),
    urllib.request.HTTPSHandler(context=ssl.create_default_context(cafile="/tmp/tls.crt")),
)
password = Path("/tmp/password")
agent_id = Path("/tmp/agent")


def api(path, body=None):
    headers = {"Origin": origin, "Content-Type": "application/json"}
    if body is not None and path != "auth/context":
        headers["X-CSRF-Token"] = api("auth/context", {})["csrf_token"]
        if not path.startswith("auth/"):
            headers["Idempotency-Key"] = str(uuid.uuid4())
    data = None if body is None else json.dumps(body).encode()
    request = urllib.request.Request(f"{origin}/api/v1/{path}", data, headers)
    with client.open(request, timeout=10) as response:
        return json.load(response)


def wait_for(label, check, seconds=60):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        if check():
            print(label, file=sys.stderr)
            return
        time.sleep(2)
    raise RuntimeError(f"did not observe {label}")


def denied():
    # Resolve separately so a DNS failure cannot masquerade as enforcement.
    ip = socket.gethostbyname("almanac.almanac.svc")
    try:
        with socket.create_connection((ip, 443), timeout=2):
            return False
    except (TimeoutError, ConnectionRefusedError):
        return True


def collect():
    agent = agent_id.read_text()

    def connected():
        runtime = api(f"agents/{agent}").get("runtime") or {}
        return runtime.get("reachability") == "connected"

    wait_for("authorized agent connection", connected)
    source = api("datasources", {
        "name": "metrics", "display_name": "Metrics", "agent_id": agent,
        "provider": "prometheus", "configuration_format": "prometheus-http-v1",
        "endpoint": "http://metrics.default.svc:8428", "polling_interval_seconds": 15,
        "tls": {"insecure_skip_verify": False, "ca_pem": None},
        "authentication": {"mode": "none", "username": None,
                           "password_secret": {"action": "clear"}, "token_secret": {"action": "clear"}},
    })
    wait_for("configured collector", lambda: any(
        item["provider"] == "prometheus" and item["availability"] == "available"
        for item in api(f"providers?agent_id={agent}")["items"]
    ))
    sli = api("slis", {
        "name": "requests", "display_name": "Requests", "datasource_id": source["id"],
        "measurement_kind": "event_counts", "component_mode": "interval_count",
        "good_query": "vector(99)", "total_query": "vector(100)",
    })

    def exact():
        observation = api("slis/" + sli["id"]).get("latest_observation") or {}
        return observation.get("good_count") == "99" and observation.get("total_count") == "100"

    wait_for("exact 99/100 observation", exact, 180)


if __name__ == "__main__":
    os.umask(0o077)
    stage = sys.argv[1]
    if stage == "deny":
        wait_for("blocked ingress from unselected client", denied, 30)
        sys.exit(0)
    api("auth/login", {"login": "admin", "password": password.read_text()})
    if stage == "bootstrap":
        replacement = secrets.token_hex(32)
        api("auth/password", {"new_password": replacement})
        password.write_text(replacement)
        registration = api("agents", {"name": "collector", "display_name": "Collector"})
        agent_id.write_text(registration["agent"]["id"])
        Path("/tmp/token").write_text(registration["token"])
    elif stage == "collect":
        collect()
    else:
        raise ValueError("unknown stage")
