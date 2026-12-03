import fcntl
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import time


SITE = Path("/etc/nginx/conf.d/ez-x.conf")
INSTALL = Path("/etc/ez-x")
STATUS = Path("/var/lib/ez-x-network/port.json")
REQUEST = "/var/lib/ez-x/port-request"
PORT = INSTALL / "panel-port"
RESTRICT = """    # EZ-X public routes
    location ~ ^/(panel(/|$)|api/(?!health$)) {
        return 404;
    }
"""


def atomic_write(path, content, mode):
    staged = tempfile.NamedTemporaryFile(dir=path.parent, delete=False)
    try:
        with staged:
            staged.write(content)
            staged.flush()
            os.fsync(staged.fileno())
        os.chmod(staged.name, mode)
        os.replace(staged.name, path)
    finally:
        if os.path.exists(staged.name):
            os.unlink(staged.name)


def run(*command):
    return subprocess.run(command, check=True, capture_output=True, timeout=10).stdout


def configure(original, domain, old_port, port):
    http_prefix = re.compile(r"(?m)^(    listen )" + str(old_port) + r"( ssl(?: http2)?;)$")
    if old_port != 443:
        result, changed = http_prefix.subn(r"\g<1>" + str(port) + r"\g<2>", original)
        if changed != 1:
            raise ValueError("the managed NGINX listener was not found")
        return result.replace(f"https://{domain}:{old_port}$", f"https://{domain}:{port}$").replace(
            f"https://{domain}:{old_port}/panel/", f"https://{domain}:{port}/panel/"
        )

    pattern = re.compile(r"(?ms)^server \{\n +listen 127\.0\.0\.1:9443 ssl(?: http2)?;\n.*?^\}\n")
    match = pattern.search(original)
    if not match or "location / {\n        proxy_pass http://127.0.0.1:61337;" not in match[0]:
        raise ValueError("the legacy managed NGINX configuration was not found")
    admin = match[0].replace("listen 127.0.0.1:9443 ", f"listen {port} ", 1)
    admin = admin.replace("proxy_set_header Host $host;", "proxy_set_header Host $http_host;")
    public = match[0].replace("    location / {", RESTRICT + "    location / {", 1)
    before_public = original[:match.start()]
    redirects = f"""    location = /panel {{
        return 301 https://{domain}:{port}/panel/$is_args$args;
    }}
    location ^~ /panel/ {{
        return 301 https://{domain}:{port}$request_uri;
    }}
"""
    if "    location / {\n" in before_public:
        before_public = before_public.replace("    location / {\n", redirects + "    location / {\n", 1)
    return before_public + public + original[match.end():] + "\n" + admin


def change_port(domain, old_port, port):
    if not 1024 <= port <= 65535 or port in (61337, 9443, 2049, 3659, 4045, 4190, 5060, 5061, 6000, 6566, 6697, 10080) or 6665 <= port <= 6669:
        raise ValueError("port is reserved or blocked by browsers")
    if port == old_port:
        return
    if run("ss", "-H", "-ltn", f"sport = :{port}").strip():
        raise ValueError("the requested TCP port is occupied")
    original = SITE.read_bytes()
    replacement = configure(original.decode(), domain, old_port, port)
    atomic_write(SITE, replacement.encode(), 0o644)
    try:
        run("nginx", "-t")
        run("systemctl", "reload", "nginx")
        for attempt in range(8):
            try:
                body = run("curl", "-fsS", "--noproxy", "*", "--max-time", "2",
                           "--resolve", f"{domain}:{port}:127.0.0.1", f"https://{domain}:{port}/api/health")
                health = json.loads(body)
                if isinstance(health, dict) and health.get("status") == "ok":
                    break
            except (subprocess.SubprocessError, ValueError):
                pass
            time.sleep(0.5)
        else:
            raise ValueError("the new HTTPS port did not pass its health check")
        if b"Status: active" in run("env", "LC_ALL=C", "ufw", "status"):
            run("ufw", "allow", f"{port}/tcp", "comment", "EZ-X panel HTTPS")
        atomic_write(PORT, f"{port}\n".encode(), 0o600)
    except Exception:
        atomic_write(SITE, original, 0o644)
        run("nginx", "-t")
        run("systemctl", "reload", "nginx")
        raise


def main():
    domain = (INSTALL / "installed").read_text().strip()
    if not re.fullmatch(r"[a-z0-9][a-z0-9.\-]{0,252}", domain):
        raise ValueError("invalid managed panel domain")
    port = int(PORT.read_text()) if PORT.is_file() else 443
    status = {"port": port}
    if "--initialize" not in sys.argv:
        try:
            request = json.loads(run("runuser", "-u", "ez-x", "--", "head", "-c", "512", REQUEST))
            if not isinstance(request, dict):
                raise ValueError("invalid port request")
            request_id = request["id"]
            if not isinstance(request_id, str) or not re.fullmatch(r"[0-9a-f]{32}", request_id) or type(request["port"]) is not int:
                raise ValueError("invalid port request")
            status["id"] = request_id
            change_port(domain, port, request["port"])
            status["port"] = request["port"]
        except ValueError as exc:
            status["error"] = str(exc)
        except (OSError, KeyError, subprocess.SubprocessError) as exc:
            print(exc, file=sys.stderr)
            status["error"] = "could not apply the new HTTPS port"
    STATUS.parent.mkdir(mode=0o755, exist_ok=True)
    atomic_write(STATUS, json.dumps(status).encode(), 0o644)
    if "--initialize" not in sys.argv:
        run("runuser", "-u", "ez-x", "--", "rm", "-f", "--", REQUEST)


if __name__ == "__main__":
    if "--initialize" in sys.argv:
        main()
    else:
        with open("/run/lock/ez-x-install.lock", "a") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            main()
