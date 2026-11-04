FROM node:24-alpine AS widget-build
COPY --from=oven/bun:1.3.1-alpine /usr/local/bin/bun /usr/local/bin/bun
WORKDIR /widget
# The named context keeps the Go build context narrow and includes widget's shared error codes.
COPY --from=widget-source . .
COPY --from=widget-contracts codes.gen.ts /frontend/lib/errors/codes.gen.ts
RUN bun install --frozen-lockfile && node build.mjs

FROM golang:1.27.1-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=widget-build /backend-core/internal/widget/static/dist/ ./internal/widget/static/dist/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/core ./cmd/core

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/core /usr/local/bin/core
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/core"]
CMD ["serve"]
