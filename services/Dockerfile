FROM golang:1.22-alpine AS build
WORKDIR /src
COPY . .
ARG SERVICE
RUN go mod tidy && \
    CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/svc ./${SERVICE}

FROM alpine:3.20
RUN apk add --no-cache curl ca-certificates
COPY --from=build /out/svc /svc
EXPOSE 8080
ENTRYPOINT ["/svc"]