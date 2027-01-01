"""Measures what no other program tells: whether each part of this machine
answers, and when its certificates end. Writes a file for node_exporter."""
import os
import pathlib
import ssl
import time
import urllib.request

SETTINGS, OUT = pathlib.Path("/settings"), pathlib.Path("/measured/parts.prom")
QUESTIONS = {
    "programs": {"core": "https://127.0.0.1:8443/v1/health/ready", "worker": "http://127.0.0.1:8471/v1/health/ready",
                 "message": "https://127.0.0.1:8453/v1/health/ready", "report": "https://127.0.0.1:8463/v1/health/ready", "partner": "https://127.0.0.1:8473/v1/health/ready",
                 "client": "https://127.0.0.1:8483/v1/health/ready",
                 "office-portal": "http://127.0.0.1:3000/office/health", "branch-portal": "http://127.0.0.1:3001/branch/health",
                 "online-portal": "http://127.0.0.1:3002/online/health",
                 "entry": "http://127.0.0.1:8080/entry-ready"},
    "decider": {"decider": "http://127.0.0.1:2381/health"},
}
here = ssl.create_default_context()
here.check_hostname = False
here.verify_mode = ssl.CERT_NONE  # it asks its own machine and sends nothing


def answers(address):
    try:
        with urllib.request.urlopen(address, timeout=4, context=here) as answer:
            return int(answer.status == 200)
    except OSError:
        return 0


def ends(file):
    return int(ssl.cert_time_to_seconds(ssl._ssl._test_decode_cert(str(file))["notAfter"]))


while True:
    lines = [f'binas_part_answers{{part="{part}"}} {answers(address)}'
             for kind in os.environ["BINAS_PARTS"].split() for part, address in QUESTIONS.get(kind, {}).items()]
    lines += [f'binas_certificate_ends_seconds{{part="{file.parent.name}"}} {ends(file)}' for file in sorted(SETTINGS.glob("*/server.pem"))]
    new = OUT.with_suffix(".new")
    new.write_text("\n".join(lines) + "\n")
    new.chmod(0o644)
    new.replace(OUT)
    time.sleep(15)
