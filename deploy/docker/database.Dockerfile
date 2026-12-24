# A server of the database: PostgreSQL, Patroni, which decides together with
# the other servers who is in charge, and pgBackRest for the backups. Build from
# the folder deploy:
#   docker build -f docker/database.Dockerfile -t binas-database:1 .
# Behind a company proxy, give its certificates: --secret id=ca,src=<file>
FROM python:3.13-trixie AS build
SHELL ["/bin/bash", "-euo", "pipefail", "-c"]
WORKDIR /build
COPY docker/database.txt ./
RUN --mount=type=secret,id=ca,required=false \
    if [ -e /run/secrets/ca ]; then export PIP_CERT=/run/secrets/ca; fi; \
    python -m venv /opt/patroni && /opt/patroni/bin/pip install --no-cache-dir --no-deps --only-binary patroni,psycopg-binary --require-hashes -r database.txt
# Both are compiled here from their released source, so that every machine gets
# the same version. The libraries that they use are those of the last image.
RUN --mount=type=secret,id=ca,required=false \
    if [ -e /run/secrets/ca ]; then export CURL_CA_BUNDLE=/run/secrets/ca; fi; \
    curl -fsSLo lz4 https://github.com/lz4/lz4/releases/download/v1.10.0/lz4-1.10.0.tar.gz; \
    curl -fsSLo pgbackrest https://github.com/pgbackrest/pgbackrest/archive/refs/tags/release/2.60.2.tar.gz; \
    sha256sum -c <<< "537512904744b35e232912055ccf8ec66d768639ff3abe5788d90d792ec5f48b  lz4"; \
    sha256sum -c <<< "56b9fd9578654aea1b619c947ef6fce7914c258b61e6a06dca16de9e468251fd  pgbackrest"; \
    mkdir lz4-source pgbackrest-source; \
    tar xzf lz4 -C lz4-source --strip-components=1; \
    tar xzf pgbackrest -C pgbackrest-source --strip-components=1; \
    make -s -C lz4-source/lib install PREFIX=/usr; \
    PATH=/opt/patroni/bin:$PATH meson setup --buildtype=release -Dlibssh2=disabled -Dlibsystemd=disabled out pgbackrest-source; \
    PATH=/opt/patroni/bin:$PATH ninja -C out src/pgbackrest; \
    /opt/patroni/bin/pip uninstall -qy meson ninja pip

FROM postgres:19
COPY --from=python:3.13-slim-trixie /usr/local/bin/python3.13 /usr/local/bin/
COPY --from=python:3.13-slim-trixie /usr/local/lib /usr/local/lib
COPY --from=build /opt/patroni /opt/patroni
COPY --from=build /build/out/src/pgbackrest /usr/local/bin/
RUN ldconfig && ln -s python3.13 /usr/local/bin/python3 && ln -s python3.13 /usr/local/bin/python \
    && mkdir -p /var/log/pgbackrest /var/spool/pgbackrest /var/lib/pgbackrest /measured \
    && chown postgres:postgres /var/log/pgbackrest /var/spool/pgbackrest /var/lib/pgbackrest /measured
COPY database/server /opt/binas
ENV PATH=/opt/binas:/opt/patroni/bin:/usr/lib/postgresql/19/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin \
    PATRONICTL_CONFIG_FILE=/run/postgresql/patroni.yml \
    PGBACKREST_CONFIG=/run/postgresql/pgbackrest.conf PGHOST=/run/postgresql PYTHONUNBUFFERED=1
RUN patroni --version && pgbackrest version
USER postgres
STOPSIGNAL SIGTERM
ENTRYPOINT ["start.py"]
