FROM --platform=$BUILDPLATFORM golang:1.27.4-bookworm AS compile
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
ARG TARGETARCH
RUN for name in web dispatcher runner; do CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -trimpath -o /out/$name ./cmd/$name || exit 1; done

FROM scratch AS base
COPY --from=compile /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
USER 65532:65532
FROM base AS web
COPY --from=compile /out/web /web
EXPOSE 8080
ENTRYPOINT ["/web"]
FROM base AS dispatcher
COPY --from=compile /out/dispatcher /dispatcher
ENTRYPOINT ["/dispatcher"]

FROM hashicorp/terraform:1.16.7 AS providers
WORKDIR /deployment
COPY build/root/ ./
RUN terraform init -backend=false -input=false -lockfile=readonly && terraform validate && terraform test && mv .terraform/providers /providers && rm -r .terraform expiry.tftest.hcl && mkdir /scratch && chmod 1777 /scratch
FROM base AS runner
COPY --from=providers /bin/terraform /usr/local/bin/terraform
COPY --from=providers /providers /providers
COPY --from=providers --chown=65532:65532 /deployment /deployment
COPY --from=providers --chown=65532:65532 /scratch /tmp
COPY --from=compile /out/runner /runner
WORKDIR /deployment
ENTRYPOINT ["/runner"]
