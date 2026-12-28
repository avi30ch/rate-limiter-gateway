FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/echo .

FROM alpine:3.20
RUN apk add --no-cache ca-certificates wget
COPY --from=build /out/echo /usr/local/bin/echo
EXPOSE 8081
USER nobody
ENTRYPOINT ["/usr/local/bin/echo"]
