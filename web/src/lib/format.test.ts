import assert from "node:assert/strict";
import { test } from "node:test";
import { baseName, bytes, generatePassword, isArchive, joinPath, parentPath, passwordProblem, validName, validSchedule } from "./format.ts";

test("bytes", () => {
  assert.equal(bytes(0), "0 B");
  assert.equal(bytes(1536), "1.5 KB");
  assert.equal(bytes(10 * 1024 * 1024), "10 MB");
  assert.equal(bytes(-1), "—");
});

test("paths", () => {
  assert.equal(joinPath("/", "www"), "/www");
  assert.equal(joinPath("/www/", "a.php"), "/www/a.php");
  assert.equal(parentPath("/www/site/a"), "/www/site");
  assert.equal(parentPath("/www"), "/");
  assert.equal(baseName("/www/site.uz/"), "site.uz");
});

test("names", () => {
  assert.ok(validName("index.php"));
  for (const bad of ["", ".", "..", "a/b", "x\0"]) assert.ok(!validName(bad), bad);
  assert.ok(isArchive("site.tar.gz") && isArchive("a.ZIP") && !isArchive("a.gz"));
});

test("generated passwords satisfy the policy", () => {
  for (let i = 0; i < 200; i++) assert.equal(passwordProblem(generatePassword()), null);
  assert.equal(passwordProblem("short1A"), "short");
  assert.equal(passwordProblem("alllowercase1"), "mix");
  assert.equal(passwordProblem("Has space 1A"), "charset");
});

test("crontab schedules", () => {
  assert.ok(validSchedule("*/5 * * * *"));
  assert.ok(validSchedule("0 3 1,15 * 1-5"));
  for (const bad of ["* * * *", "* * * * mon", "* * * * *; id", ""]) assert.ok(!validSchedule(bad), bad);
});
