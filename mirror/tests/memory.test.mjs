import test from "node:test"
import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import { mkdtempSync, mkdirSync, writeFileSync, rmSync } from "node:fs"
import { tmpdir } from "node:os"
import { join } from "node:path"
import { fileURLToPath } from "node:url"

test("board sampler distinguishes available memory, swap counters and per-process PSS", t => {
  const proc = mkdtempSync(join(tmpdir(), "mirror-proc-"))
  t.after(() => rmSync(proc, { recursive: true }))
  writeFileSync(join(proc, "meminfo"), "MemTotal: 1048576 kB\nMemAvailable: 262144 kB\nSwapTotal: 2048 kB\nSwapFree: 1024 kB\n")
  writeFileSync(join(proc, "vmstat"), "pswpin 39\npswpout 92\n")
  mkdirSync(join(proc, "1234"))
  writeFileSync(join(proc, "1234/smaps_rollup"), "Rss: 6144 kB\nPss: 3072 kB\nPss_Anon: 4096 kB\n")
  mkdirSync(join(proc, "2345"))
  writeFileSync(join(proc, "2345/smaps_rollup"), "")
  const script = fileURLToPath(new URL("../tools/memory.sh", import.meta.url))
  const output = execFileSync("sh", [script, "1234", "2345", "3456"], {
    encoding: "utf8", env: { ...process.env, PROC_ROOT: proc }
  })
  assert.match(output, /total_mib=1024\.0 available_mib=256\.0 available_pct=25\.0 swap_used_mib=1\.0/)
  assert.match(output, /pswpin_pages=39\npswpout_pages=92/)
  assert.match(output, /pid=1234 pss_mib=3\.0\npid=2345 pss_mib=unavailable\npid=3456 pss_mib=unavailable/)
})
