FROM node:22-alpine@sha256:c610fcdfb1d5b4740dd70c284ed3cb16bb857e0f7166196e36a5501df7a3aa32 AS web
WORKDIR /web
COPY web/admin/package*.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --no-fund --no-audit
COPY web/admin/ ./
RUN npm run build

FROM golang:1.26.6@sha256:0d1d3a794be25f809dd2cb3160d8c73276c4056a9f8242a138e908ddeee7b6b6 AS build
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
COPY projects/classroom/go.mod projects/classroom/go.mod
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd cmd
COPY internal internal
COPY pkg pkg
COPY study study
COPY datasets datasets
COPY projects projects
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -p 3 -trimpath -o /out/ ./cmd/... && \
    go -C projects/crossborder build -p 3 -trimpath -o /out/crossborder ./cmd/simulator && \
    go -C projects/insurance build -p 3 -trimpath -o /out/insurance ./cmd/simulator

FROM docker:27-cli@sha256:851f91d241214e7c6db86513b270d58776379aacc5eb9c4a87e5b47115e3065c AS runner
COPY --from=build /out/sandbox-runner /usr/local/bin/sandbox-runner
ENTRYPOINT ["/usr/local/bin/sandbox-runner"]

FROM busybox:1.37.0@sha256:9db7b59979c38555a39def84a31fb98b5296952f9e3afd4f6f11f05b07adfab0 AS classroom
WORKDIR /app
COPY --from=build /out/ /app/bin/
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=web /web/dist/ web/admin/dist/
COPY migrations migrations
COPY projects/crossborder/knowledge /scenarios/crossborder/knowledge
COPY projects/insurance/knowledge /scenarios/insurance/knowledge
USER 65532:65532
CMD ["/app/bin/server"]
