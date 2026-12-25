FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -o /bin/shop/ ./cmd/...

FROM alpine:3.23
WORKDIR /app
COPY --from=build /bin/shop/ ./
COPY docs ./docs
USER 65532:65532
EXPOSE 8080
CMD ["/app/api"]
