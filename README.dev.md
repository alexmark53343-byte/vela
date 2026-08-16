# Vela

A local-first AI action assistant for Windows.

Press one shortcut, say what you want in plain language, and let the PC do it.
Vela is not a chatbot: the model is a component, and the product is the pipeline
that turns natural language into **safe, verified** actions on Windows.

```
REQUEST → UNDERSTAND → PLAN → GUARDRAIL → EXECUTE → VERIFY → DONE
```

---

## Status

**Phase 3 complete** — requests are understood, validated and planned.

| Phase | Scope | State |
|------|-------|-------|
| 1 | Windows shell, tray, global hotkey, popup, hardware detection | **done** |
| 2 | Local model runtime, model manager, automatic selection, download | **done** |
| 3 | Structured intent, planner, tool registry | **done** |
| 4 | Filesystem search, process inspection, safe actions | next |
| 5 | Guardrail, Executor, Verifier, confirmation system | planned |
| 6–12 | Process control, OBS, wallpaper, Minecraft, install, codegen, QA | planned |

What works today: the app lives in the tray, `Ctrl+Space` summons a frameless
glass panel, it profiles the machine, picks a model to match, and — once the
user approves — downloads it with a pinned checksum, installs a pinned
llama.cpp build, and supervises the inference runtime with idle unloading and
fallback to a smaller model.

Typing a request now produces a structured, validated action and an ordered
plan of the tool calls it would take. Nothing runs: every plan is marked not
runnable until the executor exists, and the panel says so. Answering in prose
instead would make this the chatbot the specification rules out.

---

## Build

Requires Go 1.22+ on Windows. No cgo, no C compiler, no Node.

```bash
go build -ldflags "-H windowsgui -s -w" -o build/Vela.exe ./cmd/vela
```

`-H windowsgui` suppresses the console window. The result is one static
executable, around 7.5 MB, with no runtime to install.

```bash
go test ./...
```

The WebView2 **runtime** must be present. It ships with Windows 11 and with
recent Windows 10 updates.

---

## Architecture

```
cmd/vela            entry point; owns the UI thread
internal/
  win               hand-rolled Win32: window class, message loop, DWM
                    acrylic, tray icon, global hotkey, drag
  ui                popup host: WebView2 embedded in our own HWND, plus the
                    JSON bridge to the interface
  uiweb             the interface itself, embedded in the binary and served
                    over loopback behind a per-run secret
  shell             the resident application: tray menu, hotkey, panel,
                    detection, the bridge method table
  hardware          CPU / RAM / GPU / VRAM / storage / OS detection and the
                    capability tiering
  appstate          the explicit lifecycle state machine
  config            settings, with validation that repairs rather than refuses
  logx              structured local logging, redacted by construction
  model             the local AI: catalogue, selection, install, and the
                    llama.cpp runtime process
  intent            the request as a validated structure: schema, parsing,
                    and the checks a grammar cannot express
  planner           intent to an ordered list of tool calls
  tools             the allowlist, with risk and confirmation declared once
  fetch             resumable, verified, cancellable downloads
  brand             the identity mark, drawn in code at every icon size
  paths             every on-disk location, under one root
```

### Why this shape

**We own the HWND.** The WebView2 wrapper can create its own window, but the
panel needs a custom frame, hide-instead-of-close, a drag region, and a message
loop shared with the tray icon and the hotkey. So `internal/win` creates the
window and `internal/ui` embeds the browser into it.

**The glass is real.** CSS `backdrop-filter` blurs page content, not the
desktop. Desktop blur can only come from the compositor. The stack is:
composition acrylic on the window → transparent WebView2 → translucent CSS
layers. When the system refuses acrylic the interface is told, and thickens its
own tint instead of looking broken.

The material comes from `SetWindowCompositionAttribute` rather than the
documented `DWMWA_SYSTEMBACKDROP_TYPE`. The documented backdrop is convenient
but applies the system tint, which over a dark desktop collapses to near-black
and reads as an opaque slab. Owning the tint is what lets the panel stay
genuinely translucent — and lets it stay achromatic, since any colour cast in a
full-panel material reads as a coloured slab rather than as glass.

**The interface only presents.** It cannot decide that an action is safe or that
one succeeded. Those verdicts come from Go, over a bridge with a fixed method
table, where they can be checked.

**Nothing is trusted from the page.** The UI is served over loopback behind a
per-run secret, under a CSP that confines it to its own origin, with dev tools,
context menus and all browser permissions denied.

---

## Design language

Original, not a macOS clone: no traffic-light buttons, no borrowed components.
The vocabulary is translucent material, depth, soft light, generous spacing, one
restrained accent, and motion that is felt rather than watched.

Two materials, both neutral: frosted white for light desktops, graphite for dark
ones. The panel follows the Windows appearance by default, because a hardcoded
theme on the opposite desktop looks like a foreign object. Settings offers
Auto / Light / Dark and the swap is live — no restart.

Four depth levels, no card-inside-a-card. Status colour is used sparingly and
only to mean something: green for success, amber for attention, red for danger,
periwinkle for AI activity.

---

## Privacy

Local by default and local in fact. Nothing is uploaded. Logs record the *shape*
of what happened — the intent, the tools, the guardrail verdict, the verifier
verdict — and the redaction runs by construction: the Windows user folder, the
account name, and any field whose name looks like a secret never reach disk.
Request text is never logged, only its length.

Everything Vela writes lives under `%LOCALAPPDATA%\Vela`, so removing it is one
directory deletion.

---

## Known issues

**`Ctrl+Space` overlaps sprint-jumping in Minecraft — handled, partly.** A
registered global hotkey consumes the keystroke before the foreground
application ever sees it, so a naive binding would silently break sprint-jump
inside the game. Vela releases the shortcut whenever the focused window covers a
whole monitor and takes it back on the way out, which covers fullscreen and
borderless-windowed games alike.

The gap: a game running in a plain *window* is not detected, and there the
conflict remains. The shortcut is configurable in Settings, and the tray icon
always opens the assistant. A proper fix — recognising input-hungry
applications rather than inferring from geometry — belongs with the process
work in Phase 6.

**Dropped files give names, not paths.** The panel reacts to a drop and reads
the file names, but WebView2 does not expose a real path to page script.
Resolving a drop to a path on disk needs
`postMessageWithAdditionalObjects` / `CoreWebView2File` on the host side, which
the current wrapper does not surface. Needed before the wallpaper and OBS flows.

---

## Versioning

`0.x` is experimental; `1.x` will mean a reliable core product. Patch for fixes,
minor for new capabilities, major for architectural or product change.

---

## Bugs found by actually looking

Phase 1 built and its tests passed while the panel was invisible on screen. Four
defects only surfaced once the window was photographed and inspected:

**The interface never composited.** The panel window is created hidden and
off-screen so it can be measured before it is seen. A WebView2 controller
embedded into a hidden parent starts invisible and stays that way even after the
window is shown — the page ran, the bridge answered, the DOM had a full layout,
and nothing reached the screen. Fixed with an explicit `put_IsVisible(true)`
after embedding.

**The panel dismissed itself on every hotkey press.** Bringing a window forward
from a background process needs a brief `AttachThreadInput` to the foreground
thread, and that hand-off makes Windows send `WM_ACTIVATEAPP(0)` to the window
that is opening. Read literally it means "the user clicked away", so the panel
closed roughly 200 ms after appearing. Fixed with an activation grace period and
a foreground re-check before dismissing.

**`DwmExtendFrameIntoClientArea` blanked the browser.** The "sheet of glass"
trick that a framed window needs makes DWM own the whole client area of a
frameless popup and paint over the embedded browser. Removed.

**A byte-order mark reset the user's settings.** PowerShell's `Set-Content` and
Notepad both write a UTF-8 BOM; Go's JSON decoder rejects it; the corrupt-file
path then quarantined a perfectly good settings file and restored defaults. Now
tolerated.

Each of these is a regression test where the failure is testable, and a comment
where it is not. The habit worth keeping: a green suite says the code does what
it was told, not that the product works.

---

## The local AI

**Nothing is downloaded until the user says so.** Choosing a model and
installing one are separate calls on purpose: `Plan` decides and reports what it
would cost, `Install` is what the Download button triggers. The approval prompt
names the model, the size, and the source before anything is fetched.

**Every download is pinned and verified.** Model and runtime entries carry a
real SHA-256 and a real byte count, read from the repository listing rather than
estimated. A transfer that does not match its digest is deleted, not installed —
including its partial file, so the next attempt cannot resume from poisoned
bytes. Transfers resume, report speed and time remaining, and can be paused.

**Selection weighs what the machine can actually do.** The hardware tier is a
ceiling, not a promise: a PC classified Advanced that only has three gigabytes
free right now gets the model that fits, and is told it was downgraded. Free
disk is checked before the transfer starts, not after.

**GPU offload is sized, not assumed.** Asking llama.cpp for "all layers" on a
card that cannot hold the model is a confident plan that fails. Vela computes
how many transformer blocks fit in the available video memory and offloads
exactly that many — then says so: *"Graphics card + processor (33 of 40 layers
on the card)"*.

**A model that will not load is not the end.** The runtime is a supervised child
process. If it fails to start, Vela walks down the catalogue to a smaller model,
says which one it switched to, and keeps the request. It never claims the AI is
ready when the process is not answering.

**Memory is given back.** The runtime is unloaded after the configured idle
period, or immediately when "keep loaded" is turned off. Status never reports a
model as resident when it is not.

---

## What the model gets wrong, and who catches it

The runtime compiles the intent schema into a grammar, so the reply is always
valid JSON with the right fields and the right enums. That is the *shape*. It
says nothing about the *meaning*, and on the very first real requests a
Qwen3-14B produced all of these:

| Asked | Model produced | Caught by |
|---|---|---|
| "trova la config di minecraft" | `program_files` listed twice | deduplication |
| "bigger than 2 gb" | `min_size: 2147483648`, `size_unit: "MB"` | magnitude-vs-unit check |
| a file search | the whole sentence in `process` | field-relevance and name sanitising |

None of these are malicious and none are schema violations. They are the
plausible-but-wrong plans the specification asks to be caught before anything
runs, and every one is now a regression test with the real reply in it.

Every correction is shown to the user under the result, never applied silently:
a quietly repaired misreading is how a misread request reaches an action.

**Measured on this machine** (Ryzen 5 5600X, RTX 3050, Qwen3-14B Q4_K_M, partial
GPU offload): about 17 seconds per understanding pass. Qwen3's reasoning mode is
disabled explicitly — with it on, the same schema-constrained request took 46.2s
and 337 tokens instead of 6.5s and 44.

## The allowlist

`internal/tools` is the complete set of things Vela can do. Each entry declares
its risk, whether it must ask first, and whether its effect can be checked
afterwards. Two rules are enforced at start-up rather than trusted: nothing
above `SAFE` may run without confirmation, and every tool must be verifiable.
A tool that cannot be verified could only ever be reported as *attempted*.

The planner refuses to emit a step naming a tool that is not registered, and
marks the plan **not runnable** while the executor cannot carry its steps out —
so a plan never implies something the product cannot do. Today every plan is
unrunnable by construction: Phase 4 is the executor.

## Still wrong, and known

The model invents filters nobody asked for. Given "where is my minecraft
config" it added `modified_within_days: 30` — harmless, since it only narrows a
search, but not what was asked. That is prompt work, not a safety hole, and it
is the next thing to measure.

Understanding takes about 14 seconds on this machine with the 14B. One model is
a deliberate choice; the levers left are a shorter system prompt and fewer
schema fields.
