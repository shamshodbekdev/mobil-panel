import assert from "node:assert/strict";
import { test } from "node:test";
import { TelegramError, callBot, generateSecret, normalizeToken, siteWebhookUrl, validToken, webhookUrlProblem } from "./telegram.ts";

const TOKEN = "123456789:AAH-abcdefghijklmnopqrstuvwxyz_0123";

test("tokens", () => {
  assert.equal(normalizeToken(" 123456789:AAH-abc \n"), "123456789:AAH-abc");
  assert.equal(normalizeToken("bot123:x"), "123:x");
  assert.ok(validToken(TOKEN));
  for (const bad of ["", "123456789", "abc:AAH-abcdefghijklmnopqrstuvwxyz_0123", "123456789:short", `${TOKEN}/getMe`]) assert.ok(!validToken(bad), bad);
});

test("webhook urls", () => {
  assert.equal(webhookUrlProblem("https://shop.uz/bot.php"), null);
  assert.equal(webhookUrlProblem("https://shop.uz:8443/hook"), null);
  assert.equal(webhookUrlProblem("http://shop.uz/bot.php"), "https");
  assert.equal(webhookUrlProblem("https://shop.uz:8080/"), "port");
  assert.equal(webhookUrlProblem("https://localhost/"), "format");
  assert.equal(webhookUrlProblem("https://user:pw@shop.uz/"), "format");
  assert.equal(webhookUrlProblem("shop.uz"), "format");
  assert.equal(siteWebhookUrl("shop.uz", "bot.php"), "https://shop.uz/bot.php");
  assert.equal(siteWebhookUrl("shop.uz", "//tg/hook"), "https://shop.uz/tg/hook");
  assert.equal(siteWebhookUrl("shop.uz", ""), "https://shop.uz/");
});

test("secret tokens use Telegram's alphabet", () => {
  const s = generateSecret();
  assert.equal(s.length, 32);
  assert.match(s, /^[A-Za-z0-9_-]+$/);
  assert.notEqual(s, generateSecret());
});

test("callBot sends JSON to the bot's method and unwraps the result", async () => {
  let seen: { url: string; init?: RequestInit } | undefined;
  const ok = (async (url: string, init?: RequestInit) => {
    seen = { url, init };
    return new Response(JSON.stringify({ ok: true, result: { username: "shop_bot" } }));
  }) as typeof fetch;
  const me = await callBot<{ username: string }>(TOKEN, "getMe", undefined, ok);
  assert.equal(me.username, "shop_bot");
  assert.equal(seen?.url, `https://api.telegram.org/bot${TOKEN}/getMe`);
  assert.equal(seen?.init?.credentials, "omit");

  const denied = (async () => new Response(JSON.stringify({ ok: false, error_code: 401, description: "Unauthorized" }), { status: 401 })) as typeof fetch;
  await assert.rejects(callBot(TOKEN, "getMe", undefined, denied), (e: unknown) => e instanceof TelegramError && e.code === 401 && e.message === "Unauthorized");

  const offline = (async () => {
    throw new TypeError("Failed to fetch");
  }) as typeof fetch;
  await assert.rejects(callBot(TOKEN, "getMe", undefined, offline), (e: unknown) => e instanceof TelegramError && e.code === 0);
});
