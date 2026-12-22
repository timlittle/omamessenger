# Past marketplace review findings

Findings the Omarchy plugin marketplace review raised against earlier
versions of this plugin, grouped by kind. Each one is fixed. The review
workflow checks every release for the same kind of problem.

## Code

1. **Private content in process arguments.** Sender names, chat names
   and message text were passed as `notify-send` arguments, which any
   local user can read through `/proc/<pid>/cmdline`. Private data must
   never reach argv.
2. **Rich text left on `AutoText`.** Sender-controlled poll text reached a
   QML `Text` with the default `textFormat`, so an `<img>` tag loaded a
   remote image when displayed, revealing the viewer's IP address. Every
   text element showing untrusted content must pin its `textFormat`.
3. **Hidden text fields reading the clipboard.** Overlay `TextField`s
   stayed instantiated while hidden, and Qt reads a foreign Wayland
   clipboard offer through any live text field, with no size or time
   limit. Editable fields must exist only while visible.
4. **Unbounded image decoding.** Received sticker PNG thumbnails went
   straight to a native Qt `Image`, where compressed metadata could
   exhaust the shell's memory. Every untrusted image must be sanitised
   and bounded before a native decoder sees it.
5. **A fix that guards only new data.** Thumbnails stored by an earlier
   release were returned to the UI unsanitised after the fix. Every
   check on the way in needs a matching check on the way out of storage
   or a migration.
6. **Native middle-click paste.** A press guard still left Qt's own
   primary-selection paste running on release. Every paste must go
   through the bounded clipboard reader.
7. **A fallback that loosens a limit.** A retry after an automatically
   fetched photo failed its check used the larger limits meant for a
   download the user asked for. Retries and fallbacks must keep the
   limits of the request that started them.

## Release and install

8. **The shipped helper must match the reviewed source.** The helper
   binaries pinned in `helper-version` and `helper-checksums` must be
   built from the reviewed commit, with the same dependencies. A source
   fix is not shipped until a helper built from it is pinned.
9. **The request must target the default branch's HEAD.** A review
   covers one exact commit; any newer commit on `main` needs a new
   review.
10. **Remote source must be pinned.** Anything fetched and built must be
    fetched by full commit SHA and checked out detached.
