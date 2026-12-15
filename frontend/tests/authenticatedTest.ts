import { test as base, expect } from "@playwright/test";
import { randomUUID } from "node:crypto";
import { serverConfig } from "../../scripts/config.mjs";

type Session = { user: { id: string; email: string }; token: string };
// Real-backend tests get an isolated account instead of editing existing data.
export const test = base.extend<{}, { account: Session }>({
  account: [
    async ({ playwright }, use) => {
      const request = await playwright.request.newContext();
      try {
        const result = await request.post(
          `${serverConfig.adminOrigin}/api/auth/register`,
          {
            headers: {
              "Content-Type": "application/json",
              "X-Mockman-Admin": "1",
            },
            data: {
              email: `e2e-${randomUUID()}@example.com`,
              password: randomUUID(),
            },
          },
        );
        if (!result.ok())
          throw new Error(`Test registration failed: ${await result.text()}`);
        await use((await result.json()) as Session);
      } finally {
        await request.dispose();
      }
    },
    { scope: "worker" },
  ],
  extraHTTPHeaders: async ({ account }, use) => {
    await use({ Authorization: `Bearer ${account.token}` });
  },
  request: async ({ playwright, account }, use) => {
    const request = await playwright.request.newContext({
      extraHTTPHeaders: {
        Authorization: `Bearer ${account.token}`,
        "X-Mock-Workspace": account.user.id,
      },
    });
    try {
      await use(request);
    } finally {
      await request.dispose();
    }
  },
  storageState: async ({ account }, use) => {
    await use({
      cookies: [],
      origins: [
        {
          origin: new URL(serverConfig.dashboardOrigin).origin,
          localStorage: [{ name: "mockman.session", value: account.token }],
        },
      ],
    });
  },
});
export { expect };
