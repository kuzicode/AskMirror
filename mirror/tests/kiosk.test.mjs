import test from "node:test"
import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs"
import { tmpdir } from "node:os"
import { join } from "node:path"
import { fileURLToPath } from "node:url"

const script = fileURLToPath(new URL("../../deploy/pi-kiosk.sh", import.meta.url))
for (const shell of ["/bin/sh", "/bin/dash"].filter(existsSync)) {
  test(`kiosk isolates parent and file credentials and stops the service on browser exit (${shell})`, t => {
    const dir = mkdtempSync(join(tmpdir(), "mirror-launch-"))
    t.after(() => rmSync(dir, { recursive: true, force: true }))
    const stub = (name, source) => writeFileSync(join(dir, name), "#!/bin/sh\nset -eu\n" + source, { mode: 0o700 })
    writeFileSync(join(dir, "fixture"), 'HERMES_API_KEY="from_file"\n')
    stub("askmirror", `
      test "$HERMES_API_KEY" = from_file
      test "$MIRROR_API_KEY" = from_parent
      if [ "$#" -gt 0 ]; then test "$1" = --check; exit 0; fi
      echo $$ > "$HOME/pid"
      exec sleep 5
    `)
    stub("curl", '[ -s "$HOME/pid" ] && kill -0 "$(cat "$HOME/pid")" 2>/dev/null')
    stub("chromium", `
      test "$WAYLAND_DISPLAY" = wayland-test
      if printenv HERMES_API_KEY || printenv MIRROR_API_KEY; then exit 1; fi
      echo "$*" >> "$HOME/runs"
    `)
    const env = { PATH: dir + ":/usr/bin:/bin", HOME: dir, WAYLAND_DISPLAY: "wayland-test", MIRROR_API_KEY: "from_parent" }
    const start = (...opts) => execFileSync(shell, [script, "--env", join(dir, "fixture"), "--bin", join(dir, "askmirror"), ...opts], {
      stdio: "ignore", timeout: 6000,
      env
    })
    for (const opts of [["--setup"], []]) {
      start(...opts)
      const pid = Number(readFileSync(join(dir, "pid"), "utf8"))
      assert.ok(Number.isSafeInteger(pid) && pid > 1)
      assert.throws(() => process.kill(pid, 0), { code: "ESRCH" })
    }
    const runs = readFileSync(join(dir, "runs"), "utf8").trim().split("\n")
    assert.equal(runs.length, 2)
    assert.doesNotMatch(runs[0], /--kiosk/)
    assert.match(runs[1], /--kiosk .*\?kiosk=1/)
    assert.doesNotMatch(runs.join(" "), /--incognito/)
    assert.doesNotMatch(runs.join(" "), /--password-store/)

    const profile = join(dir, "volatile")
    start("--profile", profile, "--incognito")
    const privateRun = readFileSync(join(dir, "runs"), "utf8").trim().split("\n").at(-1)
    assert.ok(privateRun.includes("--user-data-dir=" + profile))
    assert.match(privateRun, /--incognito --kiosk .*\?kiosk=1/)
    assert.doesNotMatch(privateRun, /--password-store/)
    assert.throws(() => start("--incognito", "--setup"), { status: 2 })
    env.ASKMIRROR_HANDSFREE = "1"
    env.XDG_RUNTIME_DIR = dir
    stub("chromium", `
      if printenv MIRROR_DISPLAY_ID || printenv HERMES_API_KEY; then exit 1; fi
      echo "$*" > "$HOME/flags"
      for arg do page=$arg; done
      path=$(printf '%s' "$page" | sed 's,^file://,,')
      grep -Eq 'kiosk=1#display=[0-9a-f]{64}' "$path"
      echo "$path" > "$HOME/handoff"
    `)
    start("--incognito")
    const temp = readFileSync(join(dir, "handoff"), "utf8").trim()
    assert.ok(temp.startsWith(dir + "/askmirror-start."))
    assert.ok(!existsSync(temp))
    const flags = () => readFileSync(join(dir, "flags"), "utf8")
    assert.doesNotMatch(flags(), /--password-store/)
    env.RUNTIME_DIRECTORY = join(dir, "askmirror-kiosk")
    start("--incognito", "--profile", profile)
    assert.doesNotMatch(flags(), /--password-store/)
    start("--incognito", "--profile", join(env.RUNTIME_DIRECTORY, "chromium"))
    assert.match(flags(), /--incognito --password-store=basic --kiosk/)
    assert.match(flags(), /--disable-features=.*OptimizationGuideOnDeviceModel/)
    assert.match(flags(), /--disable-extensions/)

    // Office startup leaves verification to the server. Never display a failed startup.
    stub("askmirror", 'echo "$#" >> "$HOME/attempts"\nexit 1')
    stub("chromium", 'touch "$HOME/unexpected-browser"')
    assert.throws(() => start("--incognito", "--skip-check"), { status: 1 })
    assert.equal(readFileSync(join(dir, "attempts"), "utf8"), "0\n")
    assert.ok(!existsSync(join(dir, "unexpected-browser")))
  })
}
