"""Show recovery across worker processes against a running development wallet-ledger."""

from contextlib import contextmanager, nullcontext
import http.client
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
import socket
import subprocess
import sys
import threading
import time
from urllib.parse import urlsplit
from urllib.error import URLError
from urllib.request import Request, urlopen
import uuid


def request(base, path, payload=None, key=None):
    headers = {
        "Accept": "application/json",
        "Content-Type": "application/json",
        "Idempotency-Key": key or str(uuid.uuid4()),
    }
    data = None if payload is None else json.dumps(payload).encode()
    with urlopen(Request(base + path, data=data, headers=headers), timeout=5) as response:
        return json.load(response)


def issuer_request(base, path, payload=None):
    return request(base, path, payload)["data"]


def wait_for_server(process, base):
    deadline = time.monotonic() + 5
    while process.poll() is None and time.monotonic() < deadline:
        try:
            with urlopen(base + "/up", timeout=0.5):
                return
        except URLError:
            time.sleep(0.05)
    raise RuntimeError("Laravel HTTP server did not become ready")


@contextmanager
def demo_database():
    name = "payment_demo_" + uuid.uuid4().hex
    exec_postgres = ["docker", "compose", "exec", "-T", "postgres"]
    subprocess.run([*exec_postgres, "createdb", "-U", "payment_lab", name], check=True)
    try:
        yield f"postgres://payment_lab:payment_lab_dev@127.0.0.1:5432/{name}?sslmode=disable"
    finally:
        subprocess.run([*exec_postgres, "dropdb", "-U", "payment_lab", name], check=True)


def demo(base, binary, database_url=None, *, log=None):
    wallet = issuer_request(
        base, "/api/v1/wallets", {"owner_id": "demo-" + str(uuid.uuid4()), "currency": "IDR"}
    )["wallet_id"]
    wallet_path = f"/api/v1/wallets/{wallet}"
    issuer_request(base, wallet_path + "/topup", {"amount": "150000"})
    payment_id = str(uuid.uuid4())
    target = urlsplit(base)
    connection_type = http.client.HTTPSConnection if target.scheme == "https" else http.client.HTTPConnection
    calls = []

    class DropFirstResponse(BaseHTTPRequestHandler):
        def do_POST(self):
            upstream = connection_type(target.netloc, timeout=5)
            try:
                body = self.rfile.read(int(self.headers["Content-Length"]))
                key = self.headers["Idempotency-Key"]
                upstream.request(
                    "POST", target.path + self.path, body,
                    {"Content-Type": "application/json", "Idempotency-Key": key},
                )
                result = upstream.getresponse()
                payload = result.read()
                calls.append((result.status, result.getheader("Idempotent-Replayed"), key, json.loads(payload)))
                if len(calls) == 1 and result.status == 200:
                    self.connection.shutdown(socket.SHUT_RDWR)
                    self.close_connection = True
                    return
                self.send_response(result.status)
                self.end_headers()
                self.wfile.write(payload)
            finally:
                upstream.close()

    with ThreadingHTTPServer(("127.0.0.1", 0), DropFirstResponse) as proxy:
        threading.Thread(target=proxy.serve_forever, daemon=True).start()
        try:
            with (nullcontext(database_url) if database_url else demo_database()) as database_url:
                env = dict(os.environ, ISSUER_URL=f"http://127.0.0.1:{proxy.server_port}",
                           DATABASE_URL=database_url)

                subprocess.run([binary, "migrate", "--force"], env=env, stdout=log, stderr=log, check=True, timeout=30)
                with socket.socket() as listener:
                    listener.bind(("127.0.0.1", 0))
                    port = listener.getsockname()[1]
                lab = f"http://127.0.0.1:{port}"
                env["APP_URL"] = lab
                with subprocess.Popen([binary, "serve", "--port", str(port)], env=env, stdout=log, stderr=log) as server:
                    try:
                        wait_for_server(server, lab)
                        payment = request(lab, "/api/payments", {"wallet_id": wallet, "amount": "100000"}, payment_id)
                        assert payment["status"] == "pending", payment
                        payment_path = f"/api/payments/{payment_id}"
                        worker = [binary, "queue:work", "--max-jobs", "1", "--stop-when-empty"]
                        subprocess.run(worker, env=env, stdout=log, stderr=log, check=True, timeout=30)
                        pending = request(lab, payment_path)
                        print(pending, file=log, flush=True)
                        assert pending["status"] == "pending", pending
                        assert len(calls) == 1 and calls[0][:3] == (200, None, payment_id), calls
                        time.sleep(2.2)
                        subprocess.run(worker, env=env, stdout=log, stderr=log, check=True, timeout=30)
                        final = request(lab, payment_path)
                        print(final, file=log, flush=True)
                        assert final["status"] == "succeeded", final
                        assert final["operation_id"] == calls[0][3]["data"]["operation_id"]
                        assert len(calls) == 2 and calls[1][:3] == (200, "true", payment_id), calls
                    finally:
                        server.terminate()
        finally:
            proxy.shutdown()

    assert issuer_request(base, wallet_path)["balance"] == "50000.00"
    entries = issuer_request(base, wallet_path + "/ledger")["entries"]
    debits = [entry for entry in entries if entry["type"] == "PAYMENT"]
    assert len(debits) == 1 and debits[0]["operation_id"] == final["operation_id"], debits
    print("Verified one Rp100,000 debit and a final wallet balance of Rp50,000.", file=log, flush=True)
    return final


if __name__ == "__main__":
    demo(sys.argv[1].rstrip("/"), sys.argv[2])
