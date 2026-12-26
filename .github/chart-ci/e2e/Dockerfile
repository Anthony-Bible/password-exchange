# CI only: the chart's e2e image, told to accept the self-signed certificate of
# the TLS proxy in kind. BASE is the chromium or firefox e2e image; NO_EMAIL=1
# builds the variant for a release with notifications disabled.
ARG BASE
FROM ${BASE}
ARG NO_EMAIL=
ENV E2E_NO_EMAIL=${NO_EMAIL}
RUN mv playwright.config.ts playwright.base.config.ts
COPY playwright.config.ts ./
