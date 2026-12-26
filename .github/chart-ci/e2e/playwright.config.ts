import { defineConfig } from '@playwright/test';
import base from './playwright.base.config';

// These drive the email notification UI, which a release with notifications
// disabled does not render.
const emailSpecs =
  /invalid email format shows error|email fields required when notification enabled|email notification reveals|with email notification enabled/;

export default defineConfig(base, {
  use: { ignoreHTTPSErrors: true },
  ...(process.env.E2E_NO_EMAIL ? { grepInvert: emailSpecs } : {}),
});
