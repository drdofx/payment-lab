"""Run the payment-to-payout demo in disposable Compose databases."""

import argparse
from contextlib import contextmanager, redirect_stderr, nullcontext
from functools import partial
import json
import os
from pathlib import Path
import secrets
import socket
import subprocess
import sys
from tempfile import TemporaryDirectory, TemporaryFile
import time
from urllib.error import URLError
from urllib.request import urlopen
import uuid

ROOT = Path(__file__).resolve().parents[1]
sys.dont_write_bytecode = True
sys.path.insert(0, str(ROOT / "payment-lab" / "scripts"))
from demo import demo


def heading(label, color="36"):
    styled = f"\033[1;{color}m{label}\033[0m" if sys.stdout.isatty() and "NO_COLOR" not in os.environ else label
    print(f"\n{styled}", flush=True)


def run(*args, capture=False, timeout=60, log=None, stderr=None, **kwargs):
    return subprocess.run(
        args, check=True, text=True, stdout=subprocess.PIPE if capture else log,
        stderr=log if stderr is None else stderr,
        timeout=timeout, **kwargs,
    ).stdout


@contextmanager
def process(*args, log=None, **kwargs):
    with subprocess.Popen(args, stdout=log, stderr=log, **kwargs) as child:
        try:
            yield child
        finally:
            if child.poll() is None:
                child.terminate()
                try:
                    child.wait(timeout=12)
                except subprocess.TimeoutExpired:
                    child.kill()


def port():
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        return listener.getsockname()[1]


def wait_for_http(url, child):
    deadline = time.monotonic() + 10
    while child.poll() is None and time.monotonic() < deadline:
        try:
            with urlopen(url, timeout=0.5):
                return
        except URLError:
            time.sleep(0.1)
    raise RuntimeError(f"{url} did not become ready")


def build(temp, run):
    for module, package, binary in (
        ("payment-lab", ".", "payment-api"),
        ("wallet-ledger", "./cmd/api", "wallet-api"),
        ("wallet-ledger", "./cmd/mock-bank", "mock-bank"),
        ("wallet-ledger", "./cmd/settlement", "settlement"),
    ):
        run("go", "build", "-o", str(temp / binary), package, cwd=ROOT / module, timeout=300)


def showcase(compose, temp, mysql_port, pg_port, log):
    run_command = partial(run, log=log)
    start_process = partial(process, log=log)
    compose("up", "-d", "mysql", "postgres", timeout=180)
    for service, check in (
        ("mysql", ("mysql", "-h127.0.0.1", "-uwallet", "-pwallet_demo", "wallet", "-e", "SELECT 1")),
        ("postgres", ("pg_isready", "-h", "127.0.0.1", "-U", "payment_lab", "-d", "payment_lab")),
    ):
        deadline = time.monotonic() + 90
        while True:
            try:
                compose("exec", "-T", service, *check, capture=True,
                        stderr=subprocess.DEVNULL, timeout=5)
                break
            except (subprocess.CalledProcessError, subprocess.TimeoutExpired) as error:
                if time.monotonic() >= deadline:
                    raise RuntimeError(f"{service} did not become ready") from error
                time.sleep(0.5)
    compose("run", "--rm", "-T", "migrate", timeout=120)
    database_url = f"postgres://payment_lab:payment_lab_demo@127.0.0.1:{pg_port}/payment_lab?sslmode=disable"
    secret = secrets.token_hex(32)
    wallet_port = port()
    issuer = f"http://127.0.0.1:{wallet_port}"
    env = dict(os.environ, APP_ENV="development", MYSQL_HOST="127.0.0.1",
               MYSQL_PORT=str(mysql_port), MYSQL_DATABASE="wallet", MYSQL_USER="wallet",
               MYSQL_PASSWORD="wallet_demo", HTTP_ADDRESS=f"127.0.0.1:{wallet_port}",
               PAYOUT_WEBHOOK_SECRET=secret)
    with start_process(temp / "wallet-api", env=env, cwd=temp) as wallet_api:
        wait_for_http(issuer + "/health/ready", wallet_api)
        heading("2. Payment recovery")
        report = temp / "reconciliation.json"
        with (redirect_stderr(log) if log is not None else nullcontext()):
            payment = demo(issuer, str(temp / "payment-api"), database_url, log=log, report=report)
        print(f"  Payment {payment['id']}", flush=True)
        print("  Issuer response dropped after commit. Retry recovered the original debit.", flush=True)
        print("  pending → succeeded · one Rp100,000 debit", flush=True)

        heading("3. Reconciliation gate")
        findings = {row["status"]: row["operation_id"] for row in json.loads(report.read_text())}
        assert findings["matched"] == payment["operation_id"], findings
        mismatched = findings["mismatch"]

        bank_port = port()
        bank_url = f"http://127.0.0.1:{bank_port}"
        bank_data = temp / "bank"
        batch_id = str(uuid.uuid4())

        def settlement(*args):
            return json.loads(run_command(temp / "settlement", *args, env=env, cwd=temp, capture=True))

        create = ("create-reconciled", report, batch_id, bank_url, payment["operation_id"])
        rejected = subprocess.run(
            (temp / "settlement", *create, mismatched), cwd=temp, env=env,
            capture_output=True, text=True, timeout=30,
        )
        expected = f'payment {mismatched} held: reconciliation status "mismatch"'
        assert rejected.returncode != 0 and expected in rejected.stderr, rejected
        print(f"  Held {mismatched} · partner amount mismatch", flush=True)
        settlement(*create)
        print(f"  Admitted {payment['operation_id']} · matched", flush=True)

        heading("4. Settlement webhook")
        bank_command = (temp / "mock-bank", "-addr", f"127.0.0.1:{bank_port}", "-data", bank_data)
        # Queue the receipt while its callback destination is unavailable.
        with start_process(*bank_command, "-callback-url", issuer + "/webhooks/demo-unavailable",
                     env=env) as bank:
            deadline = time.monotonic() + 10
            while bank.poll() is None and time.monotonic() < deadline:
                with socket.socket() as client:
                    client.settimeout(0.2)
                    if client.connect_ex(("127.0.0.1", bank_port)) == 0:
                        break
                time.sleep(0.1)
            else:
                raise RuntimeError("mock bank did not become ready")
            pending = settlement("attempt", batch_id)
            assert pending["status"] == "pending", pending
        print(f"  Batch {batch_id} accepted · pending", flush=True)

        with start_process(*bank_command, "-callback-url", issuer + "/webhooks/payouts", env=env):
            deadline = time.monotonic() + 15
            while not (bank_data / f"{batch_id}.acked").exists():
                if time.monotonic() >= deadline:
                    raise RuntimeError("signed payout callback was not acknowledged")
                time.sleep(0.1)
            settled = settlement("show", batch_id)
        payouts = list(bank_data.glob("*.json"))
        assert len(payouts) == 1, payouts
        receipt = json.loads(payouts[0].read_text())
        assert settled["status"] == "settled" and settled["bank_reference"] == receipt["reference"], settled
        row = compose("exec", "-T", "mysql", "mysql", "-uwallet", "-pwallet_demo", "wallet",
                      "-N", "-B", "-e",
                      "SELECT debit_account, credit_account, amount FROM ledger_journals "
                      f"WHERE settlement_batch_id = '{batch_id}'", capture=True).strip()
        assert row == "merchant_payable\tfunding_clearing\t100000.00", row
        print("  Bank restarted. Signed callback confirmed payout · settled", flush=True)
        print(f"  Bank reference {settled['bank_reference']}", flush=True)


def showcase_run(log):
    with TemporaryDirectory(prefix="payment-showcase-") as directory:
        temp = Path(directory)
        heading("1. Isolated setup")
        print("  Building services and starting temporary MySQL and PostgreSQL.", flush=True)
        build(temp, partial(run, log=log))
        project = "payment-showcase-" + uuid.uuid4().hex[:12]
        mysql_port, pg_port = port(), port()
        while mysql_port == pg_port:
            pg_port = port()
        env = dict(os.environ, SHOWCASE_MYSQL_PORT=str(mysql_port),
                   SHOWCASE_POSTGRES_PORT=str(pg_port))

        def compose(*args, **kwargs):
            return run("docker", "compose", "-p", project, "-f",
                       str(ROOT / "scripts" / "compose.demo.yaml"),
                       *args, cwd=ROOT, env=env, log=log, **kwargs)

        try:
            showcase(compose, temp, mysql_port, pg_port, log)
        finally:
            try:
                compose("down", "-v", "--remove-orphans", capture=True, stderr=subprocess.STDOUT)
            except subprocess.CalledProcessError as error:
                print(error.stdout, file=sys.stderr)
                raise


    heading("PASS · Payment-to-payout showcase", "32")
    print("  Verified one debit per payment, one payout, and one settlement journal.")
    print("  Demo resources removed.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--verbose", action="store_true", help="show service and Compose logs")
    if parser.parse_args().verbose:
        showcase_run(None)
        return
    with TemporaryFile(mode="w+", encoding="utf-8", errors="replace") as log:
        try:
            showcase_run(log)
        except Exception:
            heading("FAIL · Demo logs", "31")
            log.seek(0)
            for line in log:
                sys.stderr.write(line)
            raise


if __name__ == "__main__":
    main()
