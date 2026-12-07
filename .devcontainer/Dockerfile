FROM golang:1.27-bookworm

RUN apt-get update && export DEBIAN_FRONTEND=noninteractive \
    && apt-get install -y --no-install-recommends \
        ca-certificates \
        curl \
        git \
        make \
        nodejs \
        npm \
    && rm -rf /var/lib/apt/lists/*
