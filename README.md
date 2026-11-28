# ScopeNest

**Isolated browser contexts for testing, research, and development.**

ScopeNest is a local Chrome Manifest V3 extension and Go native-messaging companion for opening Chromium-based browsers in genuinely separate user-data directories. It is designed for security researchers, developers, QA engineers, and bug-bounty hunters who need to use the same site as several roles without mixing login state.

Each saved or temporary container opens as a separate browser window backed by its own profile directory. Cookies, local storage, IndexedDB, cache, service workers, authentication sessions, history, permissions, and profile settings are therefore separated by the browser itself.

## Quick start

These steps install the unpacked development build for the current user. Run all commands from the repository root.

1. Install [Go 1.25 or newer](https://go.dev/dl/) and a supported Chromium-family browser. Node.js 20 or newer is needed only for repository checks and asset generation.
2. Open `chrome://extensions` (or `edge://extensions`), enable **Developer mode**, choose **Load unpacked**, and select the repository's `extension` directory.
3. Install and register the native companion for the extension's pinned development ID:

   Windows PowerShell:

   ```powershell
   powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\install-windows.ps1 -ExtensionId nnmpnmnmmfoedjeionoopgnbjnepfolh
   ```

   Linux:

   ```bash
   chmod +x scripts/install-linux.sh scripts/uninstall-linux.sh
   ./scripts/install-linux.sh nnmpnmnmmfoedjeionoopgnbjnepfolh
   ```

4. Fully close and restart the browser, pin or open ScopeNest from the toolbar, and confirm the popup or side panel loads without a native-host error.
5. Create a named or temporary container, choose a detected browser and network mode, then select **Launch**, **Current page**, or enter an HTTP(S) URL. The isolated browser window is the running container; no separate ScopeNest application or daemon needs to be started.

For agent control, choose one integration:

- Install and register [`scopenest-mcp`](docs/MCP.md) for ScopeNest's bounded, container-scoped automation tools. Enable **Allow local agent/browser automation** only on containers that this MCP server should control.
- On Windows with Google Chrome, use the optional [ChatGPT Chrome-control setup](docs/CHATGPT-CONTROL.md) to make the official browser-control extension available inside isolated profiles. This is independent of ScopeNest MCP automation.

The detailed build, prebuilt-binary, packaged-extension, removal, and troubleshooting instructions remain below.

## Why a native companion is necessary

Chrome does not expose Firefox's `contextualIdentities` API, and an extension cannot create arbitrary cookie stores for ordinary tabs. Swapping cookies would be incomplete and unsafe because modern session state also lives in storage, service workers, cache, and browser-managed databases. ScopeNest does not imitate isolation inside one window. It launches a browser with:

```text
--user-data-dir=<managed ScopeNest container>/profile
--profile-directory=Default
--new-window
--window-name=[optional icon] ScopeNest — container name
```

No shell is involved. The Go host passes every argument separately to the operating system.

### Optional ChatGPT control of isolated Chrome profiles on Windows

Chrome extensions are installed per profile, so the ChatGPT browser-control extension in Chrome's ordinary `Default` profile is not automatically present in a ScopeNest profile. Current branded Google Chrome releases also reject command-line unpacked-extension loading. ScopeNest therefore provides an explicit, reversible setup script that uses Chrome's supported per-user `ExtensionSettings` policy to normally install the official Chrome Web Store extension in every Chrome profile, including isolated ScopeNest profiles:

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\enable-chatgpt-control-windows.ps1
```

The script merges one allowlisted Web Store extension entry into `HKCU\Software\Policies\Google\Chrome\ExtensionSettings`; it refuses to overwrite malformed policy data. The `normal_installed` mode installs the extension without a prompt while still allowing the user to disable it. Because Chrome policy is browser-wide, this opt-in also applies to non-ScopeNest Chrome profiles for the same Windows user.

Close every Chrome window before enabling the policy. Then launch a ScopeNest container that uses Google Chrome, confirm the ChatGPT extension is enabled in that isolated profile, and select Chrome through the ChatGPT browser-control plugin. Repeat only the container-launch step for additional isolated profiles. Distinct container names, colors, and icons make concurrent profiles easier to identify.

This Chrome-extension path does not require **Allow local agent/browser automation** and does not use `scopenest-mcp`. Enable that container setting only if you also intend to use ScopeNest's own MCP browser tools. See [docs/CHATGPT-CONTROL.md](docs/CHATGPT-CONTROL.md) for the complete setup, verification, multi-container, troubleshooting, security, and removal procedure.

To remove only the policy entry added by ScopeNest while preserving unrelated extension policy entries:

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\disable-chatgpt-control-windows.ps1
```

Removing the policy does not delete container data. Chrome may retain an already-installed, user-disableable extension until it is removed from `chrome://extensions`.

## Features

- Create, edit, duplicate, search, filter, sort, and permanently delete named contexts.
- Assign a color and optional emoji/icon to each container, with a live preview of its browser-window identity.
- Launch a blank window, a manually entered HTTP(S) URL, or the current page.
- See running state, last launch, selected browser, and exact profile path.
- Create fresh temporary contexts that are removed after their owned browser process tree exits when safe.
- Retry failed temporary cleanup asynchronously after the first native response, or on demand with the cleanup protocol command.
- Use the polished action popup or the wider Chrome side panel.
- Detect Chrome, Chromium, Edge, and Brave on Windows and Linux, with a custom executable option.
- Keep preferences in `chrome.storage.local` and authoritative container metadata in the local host.
- Keep the base ScopeNest runtime free of analytics, advertising, telemetry, external services, and extension page-content access; the optional ChatGPT-control policy installs the separately permissioned official extension from its browser store.
- Offer a separate provider-neutral local `stdio` MCP server for deliberately limited container and explicitly opted-in browser operations.

## Architecture

```text
┌──────────────────────────── Chrome / Edge / Brave ────────────────────────────┐
│ ScopeNest popup or side panel                                                │
│   └─ chrome.storage.local (sort/filter/last browser preference only)         │
│         │ validated, versioned commands                                      │
│ MV3 service worker ── persistent chrome.runtime.connectNative port           │
└───────────────────────────────│───────────────────────────────────────────────┘
                                │ 4-byte little-endian length + strict JSON
┌───────────────────────────────▼───────────────────────────────────────────────┐
│ Go native host (stdio only; no HTTP listener)                                │
│ validation → command allowlist → locked metadata store → process manager     │
│                                      │ exec(executable, separate args)        │
└──────────────────────────────────────│────────────────────────────────────────┘
                                       ▼
                    Chromium window using a dedicated user-data directory
                    ScopeNest/containers/<random-id>/profile
```

The persistent native port lets the host observe browser-process exit while the connection remains alive. A new host invocation writes its first valid native-message response immediately, then retries temporary cleanup in the background. `ping` and `get_status` report that cleanup as `pending`, `running`, `completed`, or `failed`. Chrome, Edge, and additional profiles may each start a host process, so every metadata transaction takes a timed operating-system lock. Launches additionally reserve a container with a unique token before starting the browser.

Process ownership is platform-specific. On Windows, ScopeNest starts the browser suspended, assigns it to a private Job Object configured with `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`, and then resumes it. On Linux, it starts the browser in a dedicated process group. A close request terminates only that in-memory owned Job Object or process group, and the watcher waits for the owned tree to empty before marking the container stopped. Persisted PIDs are status hints only and are never reopened as kill authority or accepted as proof that an unowned container is running. For unowned containers, Chromium profile-lock markers are the authoritative lifecycle signal and are checked again before deletion or relaunch.

Each launch also derives a non-sensitive window label from the container's icon and name and supplies it once through Chromium's [`--window-name`](https://chromium.googlesource.com/chromium/src.git/+/master/chrome/common/chrome_switches.cc) switch. The label is single-line, whitespace-normalized, and bounded to 120 Unicode code points. On Windows, a short asynchronous poll uses only the exact launch Job Object's current process-ID list to find the first visible, unowned top-level window, then applies the container color as a best-effort DWM border/caption identity. Unsupported DWM styling never fails or terminates a browser launch. V1 styles only the initial window; later windows opened inside the same container may retain the system border. Non-Windows platforms retain the Chromium window label and intentionally skip native styling. Color is always paired with the icon and full name, and the extension preview uses ordinary DOM text APIs. This feature adds no page injection, page access, extension permission, arbitrary launch flag, or change to profile/process isolation, and it does not recolor Chrome's full toolbar or the tested webpage.

Extension requests use command-specific deadlines: 15 seconds for status and validation reads, 30 seconds for create/update/launch/close operations, and 5 minutes for profile deletion or manual temporary cleanup. The longer destructive-operation deadline accommodates large profiles and Windows antivirus scanning without making routine health checks wait unnecessarily.

## Repository layout

```text
extension/                 MV3 manifest, UI, service worker, assets, tests
native-host/cmd/           native host entry point
native-host/internal/      protocol, validation, browser, storage, host logic
native-host/manifest/      development manifest template
scripts/                   per-user Windows and Linux installers/uninstallers
docs/                      protocol and development details
tools/                     deterministic icon generator
```

## Requirements

- Chrome, Chromium, Microsoft Edge, or Brave.
- Go 1.25 or newer to build the native companion and MCP server.
- Node.js 20 or newer to run extension checks/tests and regenerate icons. The extension itself has no npm runtime dependencies.

## Build

From the repository root:

```powershell
npm.cmd run build
Set-Location native-host
go test ./...
go build -buildvcs=false -trimpath -o ..\bin\scopenest-host.exe .\cmd\scopenest-host
go build -buildvcs=false -trimpath -o ..\bin\scopenest-mcp.exe .\cmd\scopenest-mcp
```

On Linux:

```bash
npm run build
(cd native-host && go test ./...)
mkdir -p bin
(cd native-host && go build -buildvcs=false -trimpath -o ../bin/scopenest-host ./cmd/scopenest-host)
(cd native-host && go build -buildvcs=false -trimpath -o ../bin/scopenest-mcp ./cmd/scopenest-mcp)
```

`npm run assets` deterministically creates the four PNG icons from the original nested-compartment design. No CDN or downloaded asset is used.

## MCP integration

`scopenest-mcp` is an optional, separate local process for Codex Desktop and other standards-compliant MCP clients. It uses MCP over stdin/stdout only and delegates operations to the same `host.Host` validation, store, browser, certificate, locking, reservation, and process-ownership implementation used by the extension. Containers default to human-only. When **Allow local agent/browser automation** is enabled for a supported Chromium browser, ScopeNest launches that isolated profile with an ephemeral loopback DevTools endpoint. The MCP server offers **bounded, container-scoped page tools** (without arbitrary commands, JavaScript, CDP methods, deletion, trust changes, proxy/template mutation, or profile paths) **and** `scopenest_get_cdp_endpoint`, which returns the active CDP WebSocket and HTTP addresses for trusted external clients such as Playwright or Puppeteer. The bounded-tool restrictions do **not** limit an external client connected through raw CDP. The MCP client may also send page content and tool results to its model provider.

See [docs/MCP.md](docs/MCP.md) for the exact tools, build/install commands, Codex registration, model-provider privacy boundary, and separate-process ownership limitations.

## Install for development

The public key in `extension/manifest.json` pins the unpacked development extension ID to:

```text
nnmpnmnmmfoedjeionoopgnbjnepfolh
```

1. Open `chrome://extensions` (or `edge://extensions`).
2. Enable **Developer mode**.
3. Choose **Load unpacked** and select the repository's `extension` directory.
4. Install the native host with the matching ID.
5. Fully restart the browser and open ScopeNest from the toolbar.

### Windows native-host install

Run this from the repository root in PowerShell; it builds and registers the host for Chrome, Edge, and Brave under the current user:

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\install-windows.ps1 -ExtensionId nnmpnmnmmfoedjeionoopgnbjnepfolh
```

To use a prebuilt binary:

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\install-windows.ps1 -BinaryPath .\bin\scopenest-host.exe -ExtensionId nnmpnmnmmfoedjeionoopgnbjnepfolh
```

The installer copies/builds the host under `%LOCALAPPDATA%\ScopeNest\NativeHost`, writes a restricted-origin manifest, and creates only these per-user registrations:

- `HKCU\Software\Google\Chrome\NativeMessagingHosts\com.scopenest.host` (Chrome and Brave)
- `HKCU\Software\Microsoft\Edge\NativeMessagingHosts\com.scopenest.host`

On Windows, Brave uses Chromium's Chrome-compatible native-messaging registry namespace, so its explicit installer option maps to the same key as Chrome. No administrator privileges are required.

### Linux native-host install

```bash
chmod +x scripts/install-linux.sh scripts/uninstall-linux.sh
./scripts/install-linux.sh nnmpnmnmmfoedjeionoopgnbjnepfolh
```

The script builds to `${XDG_DATA_HOME:-$HOME/.local/share}/scopenest/native-host` and installs per-user manifests for Google Chrome, Chromium, Brave, and Microsoft Edge under their standard directories in `${XDG_CONFIG_HOME:-$HOME/.config}`. It does not require root.

Pass a prebuilt binary as the second argument if Go is not installed:

```bash
./scripts/install-linux.sh nnmpnmnmmfoedjeionoopgnbjnepfolh ./bin/scopenest-host
```

## Stable packaged installation

Chrome Web Store and enterprise packaging may assign or require a different extension ID. Find the installed ID on the browser's extensions page, then rerun the relevant installer with that exact ID. The native manifest must contain only:

```json
"allowed_origins": ["chrome-extension://YOUR_32_CHARACTER_ID/"]
```

Do not add wildcards. If a signed package should retain the development ID, retain the same extension key as part of the packaging process. Store-managed keys may override local packaging expectations, so always verify the final installed ID.

## Using ScopeNest

1. Create a container and select a detected browser executable. Suggested names include “Target — Anonymous”, “Target — User A”, “Target — Administrator”, and “Invited Member”.
2. Select **Launch**, **Current page**, or enter an explicit URL in the quick-open box.
3. Use a different container for each role. Every container gets a cryptographically random internal ID and a separate profile path.
4. Close the isolated browser window normally. Running state is reconciled automatically.
5. Use **Temporary** for a fresh disposable context. Its profile is removed on process exit when files are no longer held open; otherwise cleanup is marked pending and retried.

### Optional local automation

Enable **Allow local agent/browser automation** only for a container whose authenticated browser session you intend a local agent such as Codex to control. MCP cannot enable automation on an existing disabled profile through update or launch overrides; enable it in the human-operated extension first. MCP can create a new, empty automation-enabled profile and can disable automation on existing profiles. ScopeNest keeps each container's unique `--user-data-dir`; User A, User B, and Anonymous therefore keep separate cookies, storage, caches, service workers, and browser session state. On an automation-enabled launch ScopeNest requests `--remote-debugging-port=0`, giving Chromium an ephemeral loopback-only DevTools server. Chromium writes `DevToolsActivePort` in the managed profile; ScopeNest reads the active endpoint into memory rather than saving it to container metadata. **`scopenest_get_cdp_endpoint` does return the live loopback WebSocket and HTTP addresses through MCP** when the named running container has automation available.

**Two control levels:** ScopeNest's built-in browser actions require a container ID and exact current name and use opaque page IDs, with bounded snapshot/click/type/key/screenshot operations. Raw CDP is an **advanced, full-browser debugging capability**: connected tools can execute JavaScript, inspect network activity, and potentially access authenticated page state and cookies beyond the MCP tool allowlist. The current `automationEnabled` opt-in also makes raw CDP available; **there is no separate approval prompt for retrieving the endpoint**. Loopback binding limits network exposure but does not itself authorize individual local processes. Treat the endpoint as sensitive and connect only trusted local tools; other software able to discover or reach the local debugging endpoint may also attach.

For bounded MCP control, start with `scopenest_browser_status`, then `scopenest_browser_list_pages`, `scopenest_browser_open_page`, and the snapshot/click/type/key/screenshot tools. Closing the owned browser clears ScopeNest's in-memory automation state; the next launch receives a different endpoint. Disable automation and relaunch to return to human-only behavior. Do not use automation-enabled containers for systems you are not authorized to access.

Duplicate copies only the visible configuration (name, color, icon, and browser selection). It intentionally creates a fresh empty profile and never copies cookies or profile databases.

## Browser-path configuration

ScopeNest safely detects common locations:

- Windows: per-user and Program Files installations of Google Chrome, Microsoft Edge, and Brave.
- Linux: `google-chrome`, `chromium`, `chromium-browser`, `microsoft-edge`, and `brave-browser` discovered through `PATH`.

Choose **Custom executable…** to enter another Chromium-based browser. The native host canonicalizes the value, requires an existing regular file, and requires the executable bit on Linux. A configured path is validated again at every launch. Arbitrary arguments are not accepted.

## Proxy profiles, templates, and certificates

Proxy profiles are local loopback listener definitions. A new proxy defaults to enabled HTTP-proxy transport on `127.0.0.1:8080`, no bypass rules, no associated certificates, listener health checks enabled with a 1500 ms timeout, and `warn` behavior when the listener is unavailable. Proxy hosts are limited to `127.0.0.0/8`, `::1`, or `localhost`; `localhost` is stored as a literal loopback address so later DNS changes cannot redirect browser traffic.

- `warn`: launch with the configured proxy, disable QUIC, and return a warning.
- `block`: reject launch with `PROXY_LISTENER_UNAVAILABLE`.
- `direct`: explicitly launch without proxy arguments and without `--disable-quic`, reporting `directFallbackUsed`.

Disabling a proxy profile prevents any launch that references it and returns `PROXY_PROFILE_DISABLED`. Disabling the profile's health check does not disable the proxy; it only skips the bounded TCP readiness check and therefore does not apply `warn`, `block`, or `direct`.

Containers use explicit network precedence:

```text
direct
  launches direct and cannot carry proxy or template references

proxy
  uses the selected container proxy profile and may still reference a template for certificate requirements

template
  inherits the selected environment template's proxy profile and certificate requirements
```

Broken proxy, template, or certificate references are rejected. ScopeNest never silently falls back to direct networking.

Example:

```text
Certificate:
  Local Interception CA

Proxy:
  Local HTTP Proxy
  127.0.0.1:8080
  warn when unavailable

Template:
  Web Pentest
  Proxy: Local HTTP Proxy
  Certificate: Local Interception CA

Container:
  Target - Admin
  Network: Inherit Web Pentest template
```

Expected traffic path:

```text
Target - Admin browser
    -> 127.0.0.1:8080
    -> already-running interception proxy
```

ScopeNest does not launch interception tools, install browser extensions automatically, download remote certificates, accept arbitrary startup commands, accept arbitrary Chromium arguments, or pass `--ignore-certificate-errors`.

Imported certificates are stored as managed DER bytes and fingerprinted. Windows trust installation targets only `CurrentUser\Root`; repeated installation preserves whether ScopeNest originally installed the certificate. Trust operations are persisted as recoverable states (`installing`, `removing`, or `trust_error`) and reconciled on startup against the managed DER and trust-store entry. A certificate cannot be deleted while ScopeNest owns its trust-store entry, a proxy/template references it, or a trust operation is pending. If Windows already trusted the certificate before ScopeNest imported it, ScopeNest can remove only the library entry and managed DER while leaving Windows trust unchanged. Certificate deletion uses a persisted tombstone so startup can restore an interrupted staged delete or finish cleanup after metadata removal.

### Linux: persistent Chromium CA trust

Install the distro NSS utilities once (Fedora: `sudo dnf install nss-tools`; Debian/Ubuntu: `sudo apt install libnss3-tools`). Launch your intended native desktop Chromium browser once without a proxy so its NSS database exists. Import your interception CA into ScopeNest, check its SHA-256 fingerprint against the proxy's own exported CA, and explicitly select **Install Trust**. Associate it with your proxy profile or template. Subsequent launches verify the existing certificate and its SSL CA trust; there is no per-container import and no automatic trust grant.

ScopeNest uses the existing legacy `~/.pki/nssdb` SQL database if present; otherwise it uses `~/.local/share/pki/nssdb`, the Chromium M146+ default. See [Chromium Linux certificate management](https://chromium.googlesource.com/chromium/src/+/master/docs/linux/cert_management.md). This is **shared per-user trust, not per-container trust**. Flatpak, custom browsers, or builds using a different trust database are not qualified. The host checks NSS trust, not an end-to-end browser TLS connection. A missing tool/database, an expired CA, or a missing trust entry blocks launches that require it. Existing manual acknowledgments are not sufficient: select Install Trust once after upgrading. A newly generated Burp CA needs a new import and approval. No root trust changes, no certificate-error bypass, and no implicit trust grants occur. Existing externally trusted certificates are not claimed or removed by ScopeNest. Existing certificates without SSL CA trust must be reviewed manually rather than silently modified. Detach proxy/template references before removing managed trust.

IPv6 loopback listeners are supported. Chromium proxy arguments use bracketed host-port formatting, for example:

```text
--proxy-server=http=http://[::1]:8080;https=http://[::1]:8080
--proxy-server=http=https://127.0.0.1:8443;https=https://127.0.0.1:8443
--proxy-server=socks5://[::1]:1080
```

## Local data and privacy

The native host uses the OS user configuration directory:

- Windows: `%APPDATA%\ScopeNest`
- Linux: `${XDG_CONFIG_HOME:-$HOME/.config}/ScopeNest`

`containers.json` stores names, colors, icons, timestamps, generated IDs, profile paths, browser selection, and process status. Browser profile content is stored below `containers/<id>/profile`. A dedicated `containers.lock` coordinates Chrome, Edge, and other simultaneous native-host processes. Metadata is written with restrictive permissions, a timed OS-level lock, and temp-file-plus-atomic-replace semantics.

The extension stores only UI preferences in `chrome.storage.local`. ScopeNest does not maintain URL history. A URL is sent locally to the native host only when the user explicitly launches it. There is no telemetry, remote listener, analytics, advertising, or external data transfer. The extension does not inject scripts and does not read page content.

## Threat model

The native host treats extension messages as untrusted. It protects against malformed framing, oversized payloads, unknown commands, extra JSON properties, path traversal, symlink escapes, unsafe URL schemes, browser-argument injection, untrusted profile names, and accidental termination of unrelated processes. See [SECURITY.md](SECURITY.md) for boundaries and reporting guidance.

In scope are local message validation, containment within the managed data root, safe browser invocation, and avoiding unauthorized process termination. Out of scope are a compromised operating-system account, a malicious or compromised browser executable selected by the user, browser vulnerabilities, malware able to edit ScopeNest files, and sites correlating isolated profiles by IP address or other network-level signals.

## Testing and development

```powershell
npm.cmd test
npm.cmd run build
Set-Location native-host
go fmt ./...
go vet ./...
go test -race ./...
```

Linux uses `npm` instead of `npm.cmd`. Go tests cover native-message framing and limits, prompt first-message handling during deferred startup cleanup, strict requests, command rejection, URL and input validation, traversal and symlink boundaries, browser argument construction, managed child-process termination, launch success, failures after process creation, close behavior, duplicate launches, stale-watcher relaunch races, persisted-PID authority rejection and PID reuse, metadata persistence/atomic replacement, timed file locking, real cross-process updates and launch reservations, temporary cleanup, and stale process reconciliation. Extension tests cover protocol construction/parsing, validation, command-specific timeouts, storage, filtering/sorting, and unavailable-host UI state. Tests launch only test-helper subprocesses, never the user's browser.

The GitHub Actions workflow runs extension checks on Linux and runs Go vet, the complete native-host suite, repeated lifecycle/concurrency tests, and a native-host build on both Windows and Linux. Workflow results appear after the branch is pushed to GitHub.

When editing the protocol, update both `extension/src/shared/protocol.js` and the Go protocol/host packages, then update [docs/native-protocol.md](docs/native-protocol.md). Never write diagnostic text to native-host standard output; stdout is reserved for framed JSON.

## Troubleshooting

### “Specified native messaging host not found”

- Confirm the installer completed without errors.
- Confirm the browser was fully restarted.
- Confirm the manifest is in the correct browser directory/registry key.
- Confirm its `allowed_origins` exactly matches the ID shown on the extensions page.
- Rerun the installer after an ID or install-path change.

### “Access to the specified native messaging host is forbidden”

The manifest was found, but the extension ID is not authorized. Rerun the installer with the actual installed ID. Do not add a wildcard origin.

### No browsers detected

Choose **Custom executable…** and provide the full path. On Linux, ensure it is a regular executable file. The host returns a specific `INVALID_BROWSER_PATH` error if validation fails.

### Container says running after its window closed

Press **Retry** or reopen ScopeNest. For processes owned by the current host, ScopeNest waits for every process in its Windows Job Object or Linux process group. After a host restart, persisted PIDs are ignored as proof of ownership because operating systems can reuse them; unowned state is reconciled from Chromium profile-lock markers instead. If an external launcher transfers the profile to an already-running browser outside ScopeNest's ownership boundary, close that browser window normally.

### Temporary cleanup is pending

Close every window using that temporary profile and reopen ScopeNest. The host retries on startup. On Windows, antivirus scanners and the browser can briefly retain handles; cleanup remains bounded to the generated container directory.

### Browser opens the existing non-isolated window

Verify the configured executable is Chromium-based and that no one has manually launched a process with the same ScopeNest profile directory. Never reuse or pass a ScopeNest profile to another process.

## Limitations

- Containers normally open in separate browser windows. They are not isolated tabs in the same window.
- ScopeNest is not Firefox's `contextualIdentities` API.
- A full browser profile consumes more memory and disk than a normal tab.
- Isolation depends on distinct `--user-data-dir` values. Never manually reuse one profile directory across containers.
- ScopeNest separates browser storage, not network identity. Sites can still correlate sessions through IP address, TLS/network properties, browser fingerprinting, or account behavior.
- Extensions, policies, certificate stores, OS keychains, DNS caches, and other system-wide facilities may exist outside an individual profile's isolation boundary.
- Process ownership is deliberately in-memory. Persisted PIDs are never used to reacquire kill authority after a native-host restart. On Windows, closing the owning host's kill-on-close Job Object also terminates its associated browser tree; on Linux, an unexpected host exit can leave its process group running, in which case the browser must be closed normally.
- ScopeNest owns descendants created inside its Windows Job Object or Linux process group. It cannot safely adopt an already-running external Chromium process if a launcher transfers the profile outside that boundary. Profile locks prevent deletion and cleanup is retried safely.

## Uninstallation

Unload/remove the extension from the browser, then unregister the native host.

Windows (preserves container data):

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\uninstall-windows.ps1
```

Windows, including all profiles and metadata:

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\uninstall-windows.ps1 -RemoveData
```

Linux (preserves container data):

```bash
./scripts/uninstall-linux.sh
```

Linux, including all profiles and metadata:

```bash
./scripts/uninstall-linux.sh --remove-data
```

The uninstallers remove only ScopeNest's native-host manifests/registrations and installed binary. Container data is preserved unless explicitly requested.

## License

[MIT](LICENSE)
