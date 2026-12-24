FROM --platform=$BUILDPLATFORM golang:1.27.5 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags="-s -w -X github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/server.Version=$VERSION" \
    -o /out/llm-wiki-mcp ./cmd/llm-wiki-mcp
RUN install -d -m 0770 /out/dirs/logs

FROM scratch
COPY --from=build /out/llm-wiki-mcp /llm-wiki-mcp
# A new named volume mounted at /logs inherits this owner and mode: 65532 is
# the image user, group 65533 is the user of deploy/.
COPY --from=build --chown=65532:65533 /out/dirs/ /
USER 65532:65532
# 8082 is the file port, open only with WIKI_FILES_URL.
EXPOSE 8080 8082
ENTRYPOINT ["/llm-wiki-mcp"]
