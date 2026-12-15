# syntax=docker/dockerfile:1
FROM node:26-alpine

WORKDIR /workspace/web
RUN npm install -g pnpm@12.23.0

COPY package.json pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile --ignore-scripts

COPY index.html vite.config.ts postcss.config.js tsconfig.json tsconfig.app.json tsconfig.node.json ./
COPY public ./public
COPY src ./src

CMD ["pnpm", "run", "dev"]
