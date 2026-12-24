# A release that is broken on purpose, for release_test.sh.
FROM haproxy:3.4-alpine
ARG READY=200
RUN printf 'defaults\n mode http\n timeout client 5s\n timeout server 5s\n timeout connect 5s\nfrontend f\n bind :8080\n http-request return status %s if { path_beg /v1/health }\n http-request return status 500\n' "$READY" > /tmp/bad.cfg
# "migrate" and other commands do nothing.
ENTRYPOINT ["sh", "-c", "[ \"$0\" = serve ] || exit 0; exec haproxy -f /tmp/bad.cfg"]
CMD ["serve"]
HEALTHCHECK --interval=2s --timeout=2s --retries=5 CMD wget -q -O /dev/null http://127.0.0.1:8080/v1/health/ready
