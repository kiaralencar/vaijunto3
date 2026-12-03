# Auditor, ferramenta de adulteracao (demonstracao) e gerador da configuracao do consorcio
FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY internal ./internal
COPY cmd ./cmd
RUN CGO_ENABLED=0 go build -o /out/auditor ./cmd/auditor && \
    CGO_ENABLED=0 go build -o /out/adulterar ./cmd/adulterar && \
    CGO_ENABLED=0 go build -o /out/gerar-rede ./cmd/gerar-rede

FROM alpine:3.20
COPY --from=build /out/ /usr/local/bin/
COPY rede/genesis.json /rede/genesis.json
WORKDIR /
