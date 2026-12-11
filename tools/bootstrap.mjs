// Installs a dist folder on this computer the way the mods install a
// release (shared/bootstrap.js): make install.
//
//   node tools/bootstrap.mjs DIST
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { join, resolve } from "node:path";
import { INSTALL } from "../shared/bootstrap.js";

const dist = resolve(process.argv[2] ?? "dist");
const sums = createHash("sha256").update(readFileSync(join(dist, "SHA256SUMS"))).digest("hex");
// No version: a rebuilt release of the same version installs anew.
const r = spawnSync("sh", ["-c", INSTALL, "herdr-tools-install", dist, sums, ""], { stdio: "inherit" });
process.exit(r.status ?? 1);
