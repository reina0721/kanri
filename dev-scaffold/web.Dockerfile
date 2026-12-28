# syntax=docker/dockerfile:1
FROM node:22-alpine

WORKDIR /workspace/frontend
RUN corepack enable && corepack prepare pnpm@12.26.0 --activate

COPY package.json pnpm-workspace.yaml pnpm-lock.yaml tsconfig.base.json tsconfig.json vitest.config.ts ./
COPY packages ./packages
COPY apps ./apps
COPY internal ./internal
COPY tests ./tests

RUN pnpm install --frozen-lockfile --ignore-scripts

CMD ["pnpm", "--filter", "@kanri/web", "dev"]
