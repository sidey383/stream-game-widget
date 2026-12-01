FROM golang:1.26.1-alpine AS build
WORKDIR /src

COPY identity-service/go.mod identity-service/go.sum ./identity-service/
RUN cd identity-service && go mod download

COPY identity-service/. ./identity-service/
COPY openapi/. ./openapi/

WORKDIR /src/identity-service
RUN go generate ./api/...
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/identity-service ./cmd/identity-service

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/identity-service /identity-service

EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/identity-service"]
