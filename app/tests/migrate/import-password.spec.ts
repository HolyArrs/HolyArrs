import { expect, type Page, test } from "@playwright/test";
import { qbitPort } from "../fakes/ports.mjs";
import { api } from "../helpers/api.ts";
import { owner, signIn } from "../helpers/helpers.ts";

// #3433: when Import wants the password again, the box opens where Import was
// pressed, and the import goes on once it is confirmed.
test("Import asks for the password in a pop-up", async ({ page }) => {
  await signIn(page, owner());
  const call = await api(page);
  const address = `http://127.0.0.1:${qbitPort}`;
  const forget = async () => {
    for (const x of (await (await call("GET", "/migrate/snapshots")).json()).snapshots ?? []) await call("DELETE", `/migrate/snapshots/${x.id}`);
  };
  await forget();
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/settings/move");
  await page.getByRole("button", { name: "Add an app" }).first().click();
  const add = page.getByRole("dialog", { name: /^Add an app$/ });
  await add.getByLabel("App", { exact: true }).selectOption("qbittorrent");
  await add.getByLabel("Address", { exact: true }).fill(address);
  await add.locator("#move-user").fill("admin");
  await add.locator("#move-pass").fill("made-up-pass");
  await add.getByRole("button", { name: "Add qBittorrent" }).click();
  await expect(add).toBeHidden();
  await page.locator("#move-primary").click();

  // The first start is turned back as an old password check would be.
  let asked = false;
  let tries = 0;
  await page.route("**/api/v1/migrate/moves", (r) => {
    if (r.request().method() !== "POST") return r.continue();
    tries++;
    if (asked) return r.continue();
    asked = true;
    return r.fulfill({ status: 403, json: { error: "confirm your local password again", code: "reauth" } });
  });
  const start = async () => {
    await page.locator("#move-primary").click();
    await page.getByRole("dialog", { name: "Import 1 item?" }).getByRole("button", { name: "Import", exact: true }).click();
  };
  await start();
  const box = page.getByRole("dialog", { name: "Confirm your password" });
  await expect(box.locator("input[type=password]:visible")).toBeFocused();
  await expect(page.locator("#settings-reauth")).toHaveCount(0);

  // Closed without an answer: nothing starts, not even after a password check for something else.
  await page.keyboard.press("Escape");
  await expect(box).toBeHidden();
  await expect(page.locator("#move-primary")).toBeFocused();
  await page.evaluate(() => window.dispatchEvent(new CustomEvent("holyarrs:reauth", { detail: { method: "POST", path: "/other" } })));
  await box.locator("input[type=password]:visible").fill(owner().password);
  await box.getByRole("button", { name: "Confirm", exact: true }).click();
  await expect(box).toBeHidden();
  await page.waitForTimeout(500);
  expect(tries).toBe(1);

  // Pressing Import asks again, a wrong password says so, and the right one carries on.
  asked = false;
  await start();
  await box.locator("input[type=password]:visible").fill("not-the-password");
  await box.getByRole("button", { name: "Confirm", exact: true }).click();
  await expect(box.getByRole("alert")).toBeVisible();
  await box.locator("input[type=password]:visible").fill(owner().password);
  await box.getByRole("button", { name: "Confirm", exact: true }).click();
  await expect(page.getByTestId("done-result")).toContainText("Imported", { timeout: 30_000 });
  expect(tries, "the import started once").toBe(3);

  for (const d of (await (await call("GET", "/downloaders")).json()).downloaders ?? []) if (d.url === address) await call("DELETE", `/downloaders/${d.id}`);
  await forget();
});

// The same question from inside a sheet: a card on the page behind it could not be reached.
const askInSheet = async (page: Page) => {
  await page.route("**/api/v1/migrate/key-lookup", (r) =>
    (r.request().postDataJSON() as { use_plex?: boolean }).use_plex
      ? r.fulfill({ status: 403, json: { error: "confirm your local password again", code: "reauth" } })
      : r.fulfill({ json: { key: "", need_login: true, plex_available: true } }),
  );
  await page.goto("/settings/move");
  await page.getByRole("button", { name: "Add an app" }).first().click();
  const add = page.getByRole("dialog", { name: /^Add an app$/ });
  await add.getByLabel("App", { exact: true }).selectOption("seerr");
  await add.locator("#rs-host").fill("seerr.invalid");
  await add.locator(".key-fetch").click();
  await add.getByTestId("read-key-plex").click();
  return add;
};

test("A button in a sheet asks on top of the sheet, which keeps what was typed", async ({ page }) => {
  await signIn(page, owner());
  const add = await askInSheet(page);
  const box = page.getByRole("dialog", { name: "Confirm your password" });
  await expect(box.locator("input[type=password]:visible")).toBeFocused();
  await box.locator("input[type=password]:visible").fill(owner().password);
  await box.getByRole("button", { name: "Confirm", exact: true }).click();
  await expect(box).toBeHidden();
  await expect(add.locator("#rs-host")).toHaveValue("seerr.invalid");
});

test("An owner who signs in with Plex is asked on top of the sheet too", async ({ page }) => {
  await signIn(page, owner());
  await page.route("**/api/v1/auth/me", async (r) => {
    const response = await r.fetch();
    await r.fulfill({ response, json: { ...(await response.json()), has_password: false, auth_method: "plex" } });
  });
  await askInSheet(page);
  await page.getByRole("dialog", { name: "Confirm it's you first." }).getByRole("button", { name: "Sign in again" }).click({ trial: true });
});
