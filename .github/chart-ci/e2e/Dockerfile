# CI only: the chart's e2e image, told to accept the self-signed certificate of
# the TLS proxy in kind. BASE is the chromium or firefox e2e image.
ARG BASE
FROM ${BASE}
RUN mv playwright.config.ts playwright.base.config.ts
COPY playwright.config.ts ./
