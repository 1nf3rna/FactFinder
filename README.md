# README

## About

This is the official Wails React-TS template.

You can configure the project by editing `wails.json`. More information about the project settings can be found
here: https://wails.io/docs/reference/project-config

## Linux process reader

Select **Linux/Proton/Wine** and a process provider. Each provider belongs in its own directory under `~/.config/FactFinder/Providers/` with `readplan.yml` and `factbuilder.lua`.

For Hammerwatch 1.32, use **Hammerwatch Any% (Proton)** with GE-Proton10-34 and its bundled 32-bit Wine Mono. Select the provider before starting a run. The menu should show zero players. Starting Castle Hammerwatch with a Paladin should show level 1, one player, 75 HP and 50 mana. The constructor signature and managed field offsets depend on the runtime and game version.

If Linux denies access to the game's memory, use FactFinder as a parent process. Set the game's Steam launch options to the following, replacing the executable path.

```text
"/absolute/path/to/FactFinder" --launch <any_current_options> %command%
```

Steam starts FactFinder and the game together. Select the reader and provider in that window. FactFinder exits when the launched command finishes. This mode requires no system permission changes.

### Process read plans

- Set `ProcessName` to the executable basename, such as `Hammerwatch.exe`. The default bank is `process`. Set `PointerSize` to 4 or 8 bytes when the guest architecture may differ from the Linux loader. The default follows the loader's ELF class.
- Without a signature, the base is the first mapping of the executable. A watch may set `module` to another mapped filename to use its base instead.
- A top-level `pattern` searches readable executable mappings, including anonymous JIT code. Use space-separated hex bytes and `??` for wildcards. The reader adds `offset` to the first match, reads a pointer there if `deref: true`, then adds `resultOffset`.
- A watch starts at the base plus `address`. Each entry in `offsets` adds a hex offset and dereferences a pointer, except the last, which only adds the offset. For example, `[0, 0x3C, 8, 0x10]` follows three pointers and reads the field at +0x10. A null link yields the type's zero value. A failed read discards the sample.
- `String` reads a Mono UTF-16 string. A positive `stringLength` selects a bounded NUL-terminated byte string. Both are capped at 512 units. Use `when: {menuName: GameHUD}` to read a field only when an earlier string watch matches. Otherwise the field gets its zero value.

Run the optional Hammerwatch replay from the FactFinder repository with the providers repository alongside it.

```sh
HAMMERWATCH_PROVIDER="../OpenSplit-FactFinderProviders/Hannerwatch/PC/Any%" go test -race ./...
```

## Live Development

To run in live development mode, run `wails dev` in the project directory. This will run a Vite development
server that will provide very fast hot reload of your frontend changes. If you want to develop in a browser
and have access to your Go methods, there is also a dev server that runs on http://localhost:34115. Connect
to this in your browser, and you can call your Go code from devtools.

## Building

To build a redistributable, production mode package, use `wails build`.
