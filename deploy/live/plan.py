#!/usr/bin/env python3
"""Makes one folder for each machine of the live system from a plan.

    plan.py <plan.toml> <out>

A folder holds the settings (env), the names of all machines (names, for
/etc/hosts), the firewall (firewall.nft) and a list of the certificates that
the machine needs. There is no secret in it. Existing folders are filled again,
and secrets and certificates in them stay. The folder "live" is for the
computer of the administrators.
"""
import json
import pathlib
import sys
import tomllib
import urllib.parse

# Port -> what it is. The firewall is made from the same numbers.
DATABASE, PATRONI, DECIDER, DECIDER_PEER, VAULT, VAULT_PEER, STORAGE = 5432, 8008, 2379, 2380, 8200, 8201, 9000
ENTRY, ENTRY_MEASURED, CORE, CORE_INSIDE, PORTAL = 443, 8405, 8443, 8444, 8445
MESSAGE, MESSAGE_INSIDE, REPORT, REPORT_INSIDE, WORKER, PORTAL_ONLY_HERE = 8453, 8454, 8463, 8464, 8471, 3000
PARTNER, PARTNER_INSIDE, ENTRY_PARTNERS = 8473, 8474, 8440
CLIENT, ENTRY_CLIENTS, ENTRY_FIELD = 8483, 8441, 8442
MACHINE_MEASURED, LOG_MEASURED, LOGS, MONITOR, ALERTS = 9100, 9598, 6000, 9090, 9093
MESSAGE_USER, PARTNER_USER = 65533, 65531  # only these may reach the outside


class Part:
    """One entry of "runs", such as database-2."""

    def __init__(self, plan, site, machine, text):
        self.kind, _, self.number = text.partition("-")
        if self.kind not in ("programs", "database", "decider", "vault", "storage", "monitor") or not self.number.isdigit():
            sys.exit(f"{machine['name']}: {text} is not known")
        self.site, self.machine, self.address, self.domain = site["name"], machine["name"], machine["address"], plan["domain"]
        self.name = f"{text}.{self.domain}"

    def names(self):
        if self.kind == "programs":
            return [f"{program}{end}" for end in (f"-{self.number}.{self.domain}", f".{self.site}.{self.domain}") for program in ("core", "message", "report", "partner", "client", "portal")]
        if self.kind == "vault":
            return [self.name, f"vault.{self.site}.{self.domain}"]
        return [self.name]


class Plan:
    def __init__(self, file):
        with open(file, "rb") as f:
            self.plan = tomllib.load(f)
        self.sites = [s["name"] for s in self.plan["site"]]
        if len(self.sites) > 2 or len(set(self.sites)) != len(self.sites):
            sys.exit("a plan has one or two sites with different names")
        self.machines = [(s, m) for s in self.plan["site"] for m in s["machine"]]
        self.parts = [Part(self.plan, s, m, text) for s, m in self.machines for text in m["runs"]]
        if len(self.plan["institutions"]) != 1:
            sys.exit("a system has one institution for now; its programs have one access to the Vault")
        self.check()

    def of(self, kind, site=None):
        return [p for p in self.parts if p.kind == kind and site in (None, p.site)]

    def other(self, site):
        return next((s for s in self.sites if s != site), None)

    def check(self):
        for what in ("names", "addresses"):
            all_of = [m["name" if what == "names" else "address"] for _, m in self.machines]
            if len(set(all_of)) != len(all_of):
                sys.exit(f"two machines have the same {what[:-2] if what == 'addresses' else 'name'}")
        if len({p.name for p in self.parts}) != len(self.parts):
            sys.exit("two parts have the same number; the numbers count through both sites")
        for site in self.sites:
            deciders, databases, vaults = self.of("decider", site), self.of("database", site), self.of("vault", site)
            if len(databases) > 1 and len(deciders) < 3:
                sys.exit(f"{site}: two databases need three deciders, else nobody can tell which one is right")
            for kind, parts in (("deciders", deciders), ("Vaults", vaults), ("databases", databases)):
                if len({p.machine for p in parts}) != len(parts):
                    sys.exit(f"{site}: each of the {kind} needs a machine of its own")
                if kind != "databases" and len(parts) not in (1, 3, 5):
                    sys.exit(f"{site}: there are {len(parts)} {kind}; it must be 1, 3 or 5")
            if not databases or not self.of("storage", site) or not self.of("programs", site):
                sys.exit(f"{site}: it needs programs, a database and a storage")
            if len(self.of("programs", site)) > 2:
                sys.exit(f"{site}: the entry knows two machines with programs; more come with the rollout")

    # The settings of each part.

    def env(self, machine, parts):
        plan, site = self.plan, parts[0].site
        far, release = self.other(site), plan["release"]
        values = {"BINAS_MACHINE": machine["name"], "BINAS_SITE": site, "BINAS_ADDRESS": machine["address"],
                  "BINAS_PARTS": " ".join(dict.fromkeys([p.kind for p in parts] + ["watch"]))}
        for p in parts:
            if p.kind == "database":
                limits = plan.get("limits", {})
                values |= {
                    "DATABASE_RELEASE": release["database"], "DATABASE_NAME": p.name,
                    "BINAS_DATABASES": " ".join(d.name for d in self.of("database", site)),
                    "BINAS_OTHER_DATABASES": " ".join(d.name for d in self.of("database", far)) if far else "",
                    "BINAS_DECIDERS": " ".join(f"{d.name}:{DECIDER}" for d in self.of("decider", site)),
                    "BINAS_FOLLOWS_OTHER_SITE": "no" if site == self.sites[0] else "yes",
                    "BINAS_DATABASE_MEMORY": limits.get("database_memory", "256MB"),
                    "BINAS_DATABASE_LIMIT": limits.get("database_limit", "2g"),
                    "BINAS_KEEP_FOR_OTHER_SITE": limits.get("keep_for_other_site", "64GB")}
            elif p.kind == "decider":
                deciders = self.of("decider", site)
                values |= {
                    "DECIDER_NAME": p.name,
                    "BINAS_DECIDER_LIST": ",".join(f"{d.name}=https://{d.name}:{DECIDER_PEER}" for d in deciders),
                    "BINAS_DECIDER_PEERS": ",".join(d.name for d in deciders)}
            elif p.kind == "vault":
                values["VAULT_NAME"] = p.name
            elif p.kind == "storage":
                values |= {"STORAGE_NAME": p.name, "BINAS_INSTITUTIONS": " ".join(self.plan["institutions"])}
            elif p.kind == "programs":
                programs = self.of("programs", site)
                core = f"core.{site}.{p.domain}"
                portal = f"portal.{site}.{p.domain}"
                tls = "ssl verify required ca-file /run/settings/authority.pem sni str({0}) check-sni {0}"
                values |= {
                    "CORE_RELEASE": release["core"], "MESSAGE_RELEASE": release["message"], "REPORT_RELEASE": release["report"],
                    "PARTNER_RELEASE": release["partner"], "CLIENT_RELEASE": release["client"],
                    "OFFICE_PORTAL_RELEASE": release["office_portal"], "BRANCH_PORTAL_RELEASE": release["branch_portal"],
                    "ONLINE_PORTAL_RELEASE": release["online_portal"],
                    "BINAS_VAULT_ADDRESS": " ".join(f"https://{v.name}:{VAULT}" for v in self.of("vault", site)),
                    "BINAS_CORE_ADDRESS": f"https://{core}:{CORE_INSIDE}",
                    "BINAS_MESSAGE_ADDRESS": f"https://message.{site}.{p.domain}:{MESSAGE_INSIDE}",
                    "BINAS_REPORT_ADDRESS": f"https://report.{site}.{p.domain}:{REPORT_INSIDE}",
                    "BINAS_PARTNER_ADDRESS": f"https://partner.{site}.{p.domain}:{PARTNER_INSIDE}",
                    # With one machine, both places of the entry are the same one.
                    "BINAS_CORE_A": f"{programs[0].address}:{CORE}", "BINAS_CORE_B": f"{programs[-1].address}:{CORE}",
                    "BINAS_PARTNER_A": f"{programs[0].address}:{PARTNER}", "BINAS_PARTNER_B": f"{programs[-1].address}:{PARTNER}",
                    "BINAS_PARTNER_TLS": tls.format(f"partner.{site}.{p.domain}"),
                    "BINAS_CLIENT_A": f"{programs[0].address}:{CLIENT}", "BINAS_CLIENT_B": f"{programs[-1].address}:{CLIENT}",
                    "BINAS_CLIENT_TLS": tls.format(f"client.{site}.{p.domain}"),
                    "BINAS_PORTAL_A": f"{programs[0].address}:{PORTAL}", "BINAS_PORTAL_B": f"{programs[-1].address}:{PORTAL}",
                    "BINAS_CORE_TLS": tls.format(core), "BINAS_PORTAL_TLS": tls.format(portal)}
        return "".join(f'{name}="{value}"\n' for name, value in values.items())

    def institutions(self, program, who, site):
        """institutions.json of one program."""
        hosts = ",".join(d.name for d in self.of("database", site))
        near = self.of("storage", site)[0].name
        copies = self.of("storage", self.other(site) or site)[0].name
        out = []
        for code in self.plan["institutions"]:
            source = "core" if program == "report" else program
            one = {"code": code, "database": {"host": hosts, "name": f"{source}_{code}", "vault_role": f"{program}-{code}-{who}",
                                              "tls": "verify-full", "tls_root_file": "/run/certificate/authority.pem"}}
            if program == "report":
                one["database"]["copy"] = True
            if program == "client":
                one["hosts"] = self.plan["client_hosts"]
            if program == "core":
                one["hosts"] = self.plan["hosts"] + self.plan.get("field_hosts", [])
                one["audit_storage"] = {"endpoint": f"{copies}:{STORAGE}", "bucket": f"core-{code}-audit",
                                        "secret": f"core-{code}/audit-storage", "keep_days": 3653}
                # Photos and papers lie at both sites.
                one["file_storage"] = {"endpoint": f"{near}:{STORAGE}", "bucket": f"core-{code}-files", "secret": f"core-{code}/file-storage"}
                if copies != near:
                    one["file_storage"]["copy"] = f"{copies}:{STORAGE}"
            out.append(one)
        return json.dumps(out, indent=2) + "\n"

    def vault(self, p):
        others = "".join(f'  retry_join {{\n    leader_api_addr     = "https://{v.name}:{VAULT}"\n    leader_ca_cert_file = "/run/settings/authority.pem"\n  }}\n'
                         for v in self.of("vault", p.site) if v is not p)
        return f'''# Made by plan.py.
ui            = false
disable_mlock = true # the storage is on disk; the machine has no swap, see README.md
api_addr      = "https://{p.name}:{VAULT}"
cluster_addr  = "https://{p.name}:{VAULT_PEER}"

storage "raft" {{
  path    = "/vault/file"
  node_id = "{p.name}"
{others}}}
listener "tcp" {{
  address         = "0.0.0.0:{VAULT}"
  tls_cert_file   = "/run/settings/server.pem"
  tls_key_file    = "/run/settings/server.key"
  tls_min_version = "tls12"
  telemetry {{
    unauthenticated_metrics_access = true # figures only; the firewall lets in the monitoring
  }}
}}
telemetry {{
  prometheus_retention_time = "24h"
  disable_hostname          = true
}}
'''

    def doors(self, p):
        """What a part answers: (port, who may ask)."""
        near, monitors, admins = p.site, [m.address for m in self.of("monitor")], self.plan["admin_networks"]
        def at(kind, site=None): return [x.address for x in self.of(kind, site)]
        return {
            "database": [(DATABASE, at("database") + at("programs", near) + at("vault", near)), (PATRONI, at("database") + monitors)],
            "decider": [(DECIDER, at("database", near)), (DECIDER_PEER, at("decider", near))],
            "vault": [(VAULT, at("programs", near) + at("vault") + admins + monitors), (VAULT_PEER, at("vault", near))],
            "storage": [(STORAGE, at("database") + at("programs") + admins + monitors)],
            "programs": [(ENTRY, self.plan["staff_networks"] + admins + monitors), (ENTRY_MEASURED, monitors),
                         *([(ENTRY_PARTNERS, self.plan["partner_networks"])] if self.plan.get("partner_networks") else []),
                         *([(ENTRY_CLIENTS, self.plan["client_networks"])] if self.plan.get("client_networks") else []),
                         *([(ENTRY_FIELD, self.plan["field_networks"])] if self.plan.get("field_networks") else []),
                         *((port, at("programs", near)) for port in (CORE, CORE_INSIDE, PORTAL, MESSAGE_INSIDE, REPORT_INSIDE, PARTNER, PARTNER_INSIDE, CLIENT))],
            "monitor": [(MONITOR, admins + monitors), (ALERTS, admins + monitors), (LOGS, [m["address"] for _, m in self.machines])],
        }[p.kind]

    def firewall(self, machine, parts):
        def many(items): return "{ " + ", ".join(dict.fromkeys(str(i) for i in items)) + " }"
        plan, rules = self.plan, []
        for p in parts:
            rules += [f'ip saddr {many(who)} tcp dport {port} accept comment "{p.kind}"' for port, who in self.doors(p)]
        rules.append(f'ip saddr {many(m.address for m in self.of("monitor"))} tcp dport {many([MACHINE_MEASURED, LOG_MEASURED])} accept comment "monitoring"')
        rules.append(f'ip saddr {many(plan["admin_networks"])} tcp dport 22 accept comment "administrators"')
        out = [f'ip daddr {many(m["address"] for _, m in self.machines)} accept comment "our own machines"',
               f'ip daddr {many(plan["name_servers"])} meta l4proto {{ tcp, udp }} th dport 53 accept',
               f'ip daddr {many(plan["clock_servers"])} udp dport 123 accept']
        if any(p.kind == "programs" for p in parts):
            out.append(f'meta skuid {MESSAGE_USER} tcp dport {{ 443, 465, 587 }} accept comment "the message program reaches companies outside"')
            out.append(f'meta skuid {PARTNER_USER} tcp dport {many(plan.get("partner_ports", [443]))} accept comment "the partner program reaches partners"')
        if any(p.kind == "monitor" for p in parts):
            out.append(f'tcp dport {many(self.alert_ports())} accept comment "alerts"')
        lines = "\n".join(f"        {r}" for r in rules)
        away = "\n".join(f"        {r}" for r in out)
        return f'''#!/usr/sbin/nft -f
# Made by plan.py for {machine["name"]}. Everything that is not named is refused.
destroy table inet binas
table inet binas {{
    chain input {{
        type filter hook input priority 0; policy drop;
        ct state established,related accept
        iif lo accept
        meta l4proto {{ icmp, ipv6-icmp }} limit rate 20/second accept
{lines}
        limit rate 5/minute log prefix "binas refused: "
        reject
    }}
    chain output {{
        type filter hook output priority 0; policy drop;
        ct state established,related accept
        oif lo accept
        meta l4proto {{ icmp, ipv6-icmp }} accept
{away}
        limit rate 5/minute log prefix "binas refused out: "
        reject
    }}
}}
'''

    def names(self):
        return "".join(f"{p.address} {name}\n" for p in self.parts for name in p.names())

    def targets(self, site):
        """What the monitoring of a site asks. It also watches the monitoring of the other site."""
        def group(kind, port, **labels):
            return [{"targets": [f"{name(p)}:{port}"], "labels": {"machine": p.machine, "site": p.site, **labels}} for p in self.of(kind, site)]
        def name(p): return p.names()[0]
        machines = [(s, m) for s, m in self.machines if s["name"] == site]
        first = {p.machine: p.names()[0] for p in reversed(self.parts)}
        everywhere = [{"targets": [f"{first[m['name']]}:{{port}}"], "labels": {"machine": m["name"], "site": site}} for _, m in machines]
        def with_port(port): return json.loads(json.dumps(everywhere).replace("{port}", str(port)))
        return {
            "machines": with_port(MACHINE_MEASURED), "logs": with_port(LOG_MEASURED),
            "databases": group("database", PATRONI), "vaults": group("vault", VAULT), "entries": group("programs", ENTRY_MEASURED),
            "alerts": group("monitor", ALERTS),
            "other_monitoring": [{"targets": [f"{p.name}:{MONITOR}"], "labels": {"machine": p.machine, "site": p.site}} for p in self.of("monitor") if p.site != site],
        }

    def alert_ports(self):
        given, ports = self.plan["alerts"], []
        if given.get("mail_server"):
            ports.append(int(given["mail_server"].rpartition(":")[2]))
        if given.get("web_address"):
            web = urllib.parse.urlsplit(given["web_address"])
            ports.append(web.port or (443 if web.scheme == "https" else 80))
        return ports or [443]

    def alerts(self):
        given = self.plan["alerts"]
        receiver = {"name": "people"}
        if given.get("mail_to"):
            mail = {"to": given["mail_to"], "from": given["mail_from"], "smarthost": given["mail_server"], "send_resolved": True}
            if given.get("mail_user"):
                mail |= {"auth_username": given["mail_user"], "auth_password_file": "/run/settings/mail_password"}
            receiver["email_configs"] = [mail]
        if given.get("web_address"):
            receiver["webhook_configs"] = [{"url": given["web_address"], "send_resolved": True}]
        if len(receiver) == 1:
            sys.exit("alerts: nobody would hear them; give mail_to or web_address")
        return json.dumps({"route": {"receiver": "people", "group_by": ["alertname", "site"], "group_wait": "15s", "group_interval": "1m",
                                     "repeat_interval": "4h"}, "receivers": [receiver]}, indent=2) + "\n"

    def write(self, out):
        for site, machine in self.machines:
            folder = out / machine["name"]
            parts = [p for p in self.parts if p.machine == machine["name"]]
            put(folder / "env", self.env(machine, parts))
            put(folder / "names", self.names())
            put(folder / "firewall.nft", self.firewall(machine, parts))
            certificates = [("watch", [parts[0].names()[0]])]
            for p in parts:
                certificates.append((p.kind, p.names()))
                if p.kind == "programs":
                    certificates.append(("entry", self.plan["hosts"] + self.plan["client_hosts"] + self.plan.get("field_hosts", [])))
                    for program, who in (("core", "app"), ("core", "owner"), ("message", "app"), ("message", "owner"), ("report", "app"), ("partner", "app"), ("partner", "owner"), ("client", "app"), ("client", "owner")):
                        put(folder / f"{program}-{who}" / "institutions.json", self.institutions(program, who, p.site))
                elif p.kind == "vault":
                    put(folder / "vault" / "server.hcl", self.vault(p))
                    if other := self.of("vault", self.other(p.site)) if self.other(p.site) else []:
                        # For ../vault/second-site.sh, which takes the backup of the Vault of the other site.
                        put(folder / "vault-backup" / "env", f'BINAS_VAULT_SERVERS="{" ".join(f"https://{v.name}:{VAULT}" for v in other)}"\n')
                        put(folder / "vault-backup" / "names", self.names())
                elif p.kind == "monitor":
                    for job, targets in self.targets(p.site).items():
                        put(folder / "monitor" / "targets" / f"{job}.json", json.dumps(targets, indent=2) + "\n")
                    put(folder / "monitor" / "alerts.yml", self.alerts())
            monitor = (self.of("monitor", site["name"]) or self.of("monitor") or [None])[0]
            if monitor:
                put(folder / "watch" / "env", f"BINAS_MACHINE={machine['name']}\nBINAS_SITE={site['name']}\n")
                files = {f"{what}_file": f"/run/settings/{file}" for what, file in (("crt", "server.pem"), ("key", "server.key"), ("ca", "authority.pem"))}
                put(folder / "watch" / "monitor.yaml", json.dumps({"sinks": {"monitor": {
                    "type": "vector", "inputs": ["read"], "address": f"https://{monitor.name}:{LOGS}",
                    "tls": {"enabled": True, "verify_certificate": True, **files},
                    # The monitoring may be away for hours.
                    "buffer": {"type": "disk", "max_size": 1 << 30, "when_full": "drop_newest"}}}}, indent=2) + "\n")
            put(folder / "certificates", "".join(f"{part} {' '.join(names)}\n" for part, names in certificates))
        databases = ",".join(d.name for d in self.of("database"))
        put(out / "live" / "env", "".join(f'{name}="{value}"\n' for name, value in {
            "BINAS_VAULT_SERVERS": " ".join(f"https://{v.name}:{VAULT}" for v in self.of("vault", self.sites[0])),
            "BINAS_DATABASE_HOSTS": databases,
            "BINAS_VAULT_BACKUP_ADDRESSES": ",".join(f"{v.address}/32" for v in self.of("vault")),
            "BINAS_PROGRAM_ADDRESSES": ",".join(f"{p.address}/32" for p in self.of("programs")),
            "BINAS_PROGRAM_MACHINES": " ".join(f"{p.machine}={p.address}" for p in self.of("programs")),
        }.items()))
        put(out / "live" / "names", self.names())


def put(file, content):
    """Folders are closed for everybody else on the machine; the containers may read the files."""
    if not file.parent.exists():
        file.parent.mkdir(parents=True, mode=0o755)
    file.write_text(content)
    file.chmod(0o644)


if __name__ == "__main__":
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    target = pathlib.Path(sys.argv[2])
    target.mkdir(mode=0o700, parents=True, exist_ok=True)
    Plan(sys.argv[1]).write(target)
