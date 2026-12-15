import { expect, test } from "@playwright/test";

const user = { id: "test-user", email: "mockman@getvymo.com" };
test("signup, session persistence, logout and login", async ({ page }) => {
  let token = "";
  let registrations = 0;
  await page.route("**/api/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    const authorization = route.request().headers().authorization;
    const cors = {
      "Access-Control-Allow-Origin": "*",
      "Access-Control-Allow-Headers":
        "Content-Type, X-Mockman-Admin, Authorization",
      "Access-Control-Allow-Methods": "GET, POST, PUT, DELETE, OPTIONS",
    };
    if (route.request().method() === "OPTIONS")
      return route.fulfill({ status: 204, headers: cors });
    if (path === "/api/auth/register" || path === "/api/auth/login") {
      const body = route.request().postDataJSON();
      expect(body.email).toBe(user.email);
      expect(body.password).toBe("My secure password 123!");
      if (path.endsWith("register")) registrations++;
      token = `session-${registrations}`;
      return route.fulfill({ json: { user, token }, headers: cors });
    }
    expect(authorization).toBe(`Bearer ${token}`);
    if (path === "/api/auth/me")
      return route.fulfill({ json: user, headers: cors });
    if (path === "/api/auth/logout") {
      token = "";
      return route.fulfill({ json: { ok: true }, headers: cors });
    }
    if (path === "/api/config")
      return route.fulfill({
        json: { version: 1, projects: [] },
        headers: cors,
      });
    if (path === "/api/forwarding")
      return route.fulfill({
        json: { servers: [], selectedUrl: "", commonProjectId: "" },
        headers: cors,
      });
    return route.fulfill({ json: { importBytes: 100 << 20 }, headers: cors });
  });
  await page.goto("/");
  await expect(
    page.getByRole("heading", { name: "Welcome back" }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Sign up", exact: true }).click();
  await page.getByLabel("Email", { exact: true }).fill(user.email);
  await page
    .getByLabel("Password", { exact: true })
    .fill("My secure password 123!");
  await page.getByRole("button", { name: "Sign up", exact: true }).click();
  await expect(
    page.getByRole("button", { name: "Log out", exact: true }),
  ).toBeVisible();
  expect(registrations).toBe(1);
  await page.reload();
  await expect(
    page.getByRole("button", { name: "Log out", exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Log out", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Welcome back" }),
  ).toBeVisible();
  expect(
    await page.evaluate(() => localStorage.getItem("mockman.session")),
  ).toBeNull();
  await page.getByLabel("Email", { exact: true }).fill(user.email);
  await page
    .getByLabel("Password", { exact: true })
    .fill("My secure password 123!");
  await page.getByRole("button", { name: "Log in", exact: true }).click();
  await expect(
    page.getByRole("button", { name: "Log out", exact: true }),
  ).toBeVisible();
});

test("invalid login shows the server error and stays signed out", async ({
  page,
}) => {
  await page.route("**/api/auth/login", (route) =>
    route.fulfill({
      status: 401,
      json: { error: "invalid email or password" },
      headers: { "Access-Control-Allow-Origin": "*" },
    }),
  );
  await page.goto("/");
  await page.getByLabel("Email", { exact: true }).fill(user.email);
  await page.getByLabel("Password", { exact: true }).fill("wrong-password");
  await page.getByRole("button", { name: "Log in", exact: true }).click();
  await expect(page.getByRole("alert")).toHaveText("invalid email or password");
  await expect(
    page.getByRole("heading", { name: "Welcome back" }),
  ).toBeVisible();
  expect(
    await page.evaluate(() => localStorage.getItem("mockman.session")),
  ).toBeNull();
});
