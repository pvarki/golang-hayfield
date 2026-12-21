FROM --platform=$BUILDPLATFORM golang:1.27.4-bookworm AS compile
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
ARG TARGETARCH
RUN for name in web dispatcher runner; do CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -trimpath -o /out/$name ./cmd/$name || exit 1; done

FROM compile AS staging
ADD --checksum=sha256:3a5e1171e5f5c2d41522d438f225602e4236a68fb29c32399a95921a4ae80e73 https://letsencrypt.org/certs/staging/letsencrypt-stg-root-x1.pem /roots/x1.pem
ADD --checksum=sha256:497c36c1b50c0daff30870d5908c9b97af29223d5510c5e6c24957d0cc502fb8 https://letsencrypt.org/certs/staging/letsencrypt-stg-root-x2.pem /roots/x2.pem
ADD --checksum=sha256:bf41a8c5f7fffc181e46d5df1a2b867f0efb6e169df6f0a45bd4064b1d023084 https://letsencrypt.org/certs/staging/gen-y/root-ye.pem /roots/ye.pem
ADD --checksum=sha256:73391ed55a3eb09f1284f8b548e540f5e265149c83ea0b79dd8ae97c016659d7 https://letsencrypt.org/certs/staging/gen-y/root-yr.pem /roots/yr.pem
RUN cat /roots/*.pem > /staging.pem

FROM scratch AS base
COPY --from=compile /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
USER 65532:65532
FROM base AS portal
COPY --from=staging /staging.pem /etc/hayfield/staging.pem
FROM portal AS web
COPY --from=compile /out/web /web
EXPOSE 8080
ENTRYPOINT ["/web"]
FROM portal AS dispatcher
COPY --from=compile /out/dispatcher /dispatcher
ENTRYPOINT ["/dispatcher"]

FROM hashicorp/terraform:1.16.7 AS talos
WORKDIR /cache
COPY terraform/talos/ ./
RUN terraform init -backend=false -input=false -lockfile=readonly

FROM hashicorp/terraform:1.16.7 AS providers
WORKDIR /deployment
COPY build/root/ ./
RUN terraform init -backend=false -input=false -lockfile=readonly && terraform validate && terraform test && mv .terraform/providers /providers && rm expiry.tftest.hcl && mkdir /scratch && chmod 1777 /scratch
FROM base AS runner
COPY --from=providers /bin/terraform /usr/local/bin/terraform
COPY --from=providers /providers /providers
COPY --from=talos /cache/.terraform/providers /providers
COPY --from=talos --chown=65532:65532 /cache/.terraform/modules /deployment/.terraform/modules
COPY --from=providers --chown=65532:65532 /deployment /deployment
COPY --from=providers --chown=65532:65532 /scratch /tmp
COPY --from=compile /out/runner /runner
WORKDIR /deployment
ENTRYPOINT ["/runner"]
