FROM golang:1.25-alpine AS build

WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal

RUN CGO_ENABLED=0 GOOS=linux go build -buildvcs=false -o /bin/users-service ./cmd/server

FROM alpine:3.22

RUN apk add --no-cache ca-certificates && adduser -D -H appuser
USER appuser

COPY --from=build /bin/users-service /bin/users-service

EXPOSE 8080
ENTRYPOINT ["/bin/users-service"]
