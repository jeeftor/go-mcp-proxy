FROM alpine:3.22 AS certs
RUN apk --no-cache add ca-certificates

FROM scratch
ARG TARGETPLATFORM

COPY --from=certs /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY ${TARGETPLATFORM}/go-mcp-proxy /usr/bin/go-mcp-proxy

USER 65532:65532
ENTRYPOINT ["/usr/bin/go-mcp-proxy"]
