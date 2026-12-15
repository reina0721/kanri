# syntax=docker/dockerfile:1
FROM node:26-alpine

WORKDIR /workspace/console
RUN npm install -g pnpm@12.23.0

COPY package.json pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile --ignore-scripts

COPY index.html vite.config.ts tsconfig.json tsconfig.app.json tsconfig.node.json components.json ./
COPY public ./public
COPY src ./src

CMD ["pnpm", "run", "dev"]
