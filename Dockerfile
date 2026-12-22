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

FROM scratch
COPY --from=build /out/llm-wiki-mcp /llm-wiki-mcp
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/llm-wiki-mcp"]
