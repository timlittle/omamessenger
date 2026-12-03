# Keyboard shortcuts

OmaMessenger is keyboard-first; every action also works with the mouse. **Ctrl+/** opens the command palette, which lists every command with its shortcut, so this reference only needs updating when a shortcut's keys change, not when a new command is added.

## Global

| Keys | Does |
| --- | --- |
| Ctrl+/, Ctrl+Shift+? or Ctrl+Shift+P | Command palette |
| Ctrl+K, Ctrl+T or Ctrl+G | Jump to a conversation or search messages, in one palette |
| Ctrl+N or Ctrl+Shift+K | New message |
| Ctrl+J, Alt+Shift+↓ / ↑ | Next / previous unread conversation (works from the list, an open conversation or the unread view, and keeps whichever mode you were in: writing stays writing, scrolling stays scrolling). Ctrl+J inserts a new line instead while writing (see Open conversation); Alt+Shift+↓ / ↑ still jump from there |
| Ctrl+Shift+A | Show only unread conversations, across every service and account (Esc or the same shortcut returns to the previous list) |
| Alt+↓ / ↑ | Next / previous conversation (same as above: works from any mode and keeps it) |
| Ctrl+0 / 1 / 2 / 3 | All / WhatsApp / Telegram / Signal |
| Ctrl+Tab, Ctrl+Shift+Tab | Next / previous account or service |
| Ctrl+W | Close the window (asks whether to keep running) |
| Ctrl+Q | Quit at once, with no question |
| Ctrl+R | Retry installing the helper, if it failed to install |
| Esc | Step back, in order: dismiss a helper error notice; dismiss the confirmation toast (only while focus is not in the composer or search field); close the close question, account setup, the photo viewer, the health check, What's new, the command palette or the reaction picker; cancel a delete, archive, block, risky-file or mismatched-link question; close a dialog; clear or leave the search field; clear an attachment, cancel a scheduled edit or a sent-message edit, cancel a reply, or leave the composer; close the open conversation; clear the list's own search; leave the unread view; or, with nothing left, open the close question |
| Ctrl+V or Shift+Insert, in any text field other than the composer | Paste the clipboard's text at the cursor (see Open conversation below for the composer's own paste, which also tries a clipboard image first). The Paste key, F18, Meta+Y and Ctrl+Shift+V are all recognised as the same paste too |

List navigation also works with Up/Down (as well as j/k), g/Home and G/End (first/last chat), and Tab goes to the open conversation, if one is open. Those same keys, plus m (mute), u (undo) and Ctrl+Shift+Up/Down (move pin), also work while a conversation is open, acting on whichever chat is open. The command palette's own list (Ctrl+K/Ctrl+G) also accepts Ctrl+J, Ctrl+N (next) and Ctrl+K, Ctrl+P (previous), alongside Down/Up.

Ctrl+K and Ctrl+G both open the same palette, so there is one search to reach for instead of two: typing filters conversations by title at once, unread ones first, and, after a short pause, also searches message text, listing matches in their own "Messages" section below, each showing who sent it, which conversation it is in and a snippet. Up/Down move the highlight across both sections together (j/k are not special here: they are just typed into the search field); Enter on a conversation opens it, and Enter on a message opens its conversation and highlights that exact message.

The conversation list also has its own, separate search field, above the list; no key focuses it, so it can only be reached with the mouse. Typing there filters the list the same way, and Enter or Down on it opens the first result.

"Toggle read receipts", in the command palette (Ctrl+/), switches incognito mode: off, OmaMessenger never tells a service a chat here was read, so the sender and this account's own other devices keep showing it unread, even though it still clears locally. The footer shows "Read receipts off" whenever incognito mode is on, so it is never a silent surprise. It is also a plugin setting, under the same name.

## Conversation list

| Keys | Does |
| --- | --- |
| j / k | Move the selection down / up |
| Enter, i, l or o | Open the selected conversation |
| / | Focus the list's own search field |
| m | Mute / unmute |
| Shift+A | Archive and mark read, after asking "Archive …?" first; unarchive at once, with no question, on a chat that is already archived |
| u | Undo the last archive, unarchive, mute, pin, unpin, hide or block (see below) |
| Ctrl+Shift+↑ / ↓ | Move pin up / down (only on a chat that is already pinned) |

Pin, hide and snooze are in the command palette, and are local to this computer only. Archiving syncs to the service, like mute and pin.

Archiving a chat, from Shift+A or the command palette's "Archive or unarchive chat", always asks "Archive *chat*?" first (Enter or y confirms, n or Esc cancels): a plain "a" once archived the selected chat with no warning and no way back, so the single key needs Shift held too, the same reason a bare "e" does not edit a message (see Open conversation below). Unarchiving never asks, since it only ever reverses something already confirmed: Shift+A on a chat that is already archived unarchives it at once, the same as the command palette's own toggle.

**Undo** (u): after archiving, unarchiving, muting, unmuting, pinning, unpinning, hiding, unhiding or blocking a chat, a toast names what happened and ends "· u to undo" for a few seconds; pressing u reverses exactly that, through the same service call its opposite action would make (unblocking, for a block). Only the most recent such action can be undone, and only while its own toast is still showing: dismissing it, by any means, also closes the undo window. Unblocking, and a spam report, offer no undo of their own, since the former only ever reverses a block already confirmed once and the latter also hides the chat.

If a key that archives, mutes, pins, hides, blocks, reports, deletes or marks a chat read or unread arrives within about 300ms of another plain letter key - matched to something or not - while the list or an open conversation has focus (outside the composer), OmaMessenger treats it as typing landed in the wrong place rather than a shortcut, and does nothing: a toast reads "Press i to write a message". Separately, once a plain key has matched nothing at all in the burst - the shape an ordinary mistyped letter takes - every key after it, including opening a chat or starting to write, is held back the same way, for as long as the burst keeps going: typing "hello" with the list focused, say, no longer opens the selected chat on its "l". A deliberate chain of real shortcuts, however many and however fast, is never held back this way, since none of them is ever itself a mistyped letter: replying then writing, editing then writing, and moving the selection or the highlighted message (j/k, the arrows) all still work right after another real shortcut. Once an unmatched key has started a burst, though, navigation is held back along with everything else until the burst ends or Esc clears it - j/k do not keep moving the selection "no matter what" during one. Esc clears whatever a burst had tracked, so a deliberate Esc then a shortcut typed quickly afterwards is never caught by one that started before it.

Any number of chats can be pinned; a service with its own limit (WhatsApp's own app allows three) stops that one service's copy from agreeing, but never unpins it here. Pinned chats keep their own order, newest pin at the bottom: **Move pin up** / **Move pin down** (command palette, or Ctrl+Shift+↑ / ↓) move the selected or open chat one place within the pinned group, or drag a pinned row with the mouse to reorder it directly.

**Archive all read conversations** (command palette only) archives every conversation in the current list with no unread messages, except pinned ones, after asking "Archive N read conversations?" since it is a bulk action: Enter or y confirms, n or Esc cancels.

**Snooze**: the command palette offers "Snooze until later today" (+3 hours), "tomorrow" (09:00), "next week" (Monday 09:00) and "Snooze until…" for a custom time, typed as a duration (`2h`, `30m`, `1h30m`, `5 min`, `5 minutes`, `2 hours`, optionally starting with `in `), a clock time (`18:00`) or a weekday and clock time (`mon 9:00`). A snoozed conversation is hidden from the standard list, like hide, until its time arrives, when it returns to the top of the list marked "Reminder" and triggers a desktop notification. "Show all" shows a still-snoozed conversation dimmed, labelled "Snoozed until …". **Remove snooze** (command palette) clears it early.

**Set notification sound…** (command palette only) picks an audio file for the selected or open chat's own notification sound, overriding whatever service or default sound applies otherwise; **Reset notification sound** clears it back to inheriting one. See [README.md](README.md#notifications) for how the three levels (chat, service, default) combine, and [docs/privacy.md](docs/privacy.md) for what plays, and when. **Play notification sound** (command palette only, with a chat open) previews whichever of those three levels that chat would actually use right now, through the same do-not-disturb check a real arriving message takes, so trying a choice never needs a real message to arrive first.

**Block contact**, **Unblock contact** and **Report as spam** (command palette only) apply to a direct chat's one contact; a group has none to block. Blocking asks to confirm first, since it is the whole point of the command; unblocking does not, since it only reverses a block already confirmed once. Reporting as spam asks too, then blocks the contact and hides the chat from the standard list, the way WhatsApp's and Telegram's own apps do; WhatsApp has no spam report of its own, so there it only blocks and hides. A blocked chat shows a "Blocked" label next to its name and disables the composer with a hint, rather than relying on colour alone. Leaving or reporting a group is not supported.

Ctrl+Shift+A shows the "Unread" view in place of the usual list: every unread conversation across every service and account, overriding whichever rail filter was active rather than narrowing it, the way Slack's own all-unreads view does. Opening a chat from it and reading it keeps that chat visible until you leave it or open another, so it never disappears from under the cursor. With nothing unread, it says "No unread conversations · Esc to leave".

## Starting a new conversation

Ctrl+N or Ctrl+Shift+K opens a dialog to choose an account and a contact to message.

| Keys | Does |
| --- | --- |
| ↓ / ↑, Ctrl+J / Ctrl+K | Move the highlighted contact |
| Ctrl+Tab | Switch to the next account |
| Enter | Start a chat with the highlighted contact |
| Esc | Cancel |

## Open conversation

While not writing, j/k move a highlighted message instead of scrolling by lines, and the view follows it. The highlighted message shows a key-hint row naming what you can press for it. Past the newest message, j keeps going into the chat's own queued "send later" messages, if it has any (soonest due first, clamping at the last one); k moves back the same way. A highlighted queued message shows its own key-hint row too: Enter sends it now, e loads it back into the composer to edit, and d cancels it outright - the same three keys a highlighted message answers to, since there is nothing to open, react to or delete on a row that is not one.

| Keys | Does |
| --- | --- |
| j / k | Move the highlighted message down / up |
| Ctrl+D, PageDown / Ctrl+U, PageUp | Page down / up |
| G, End / g, Home | Jump to the newest / oldest message |
| i or a | Start writing |
| Enter | Open the highlighted message's photo in the full-size viewer, or a file in your own application; play or pause its video, GIF or voice note in the chat - a video or "GIF" video never opens the full-size viewer this way, only a photo does; see Media viewer below |
| Space | Play or pause the highlighted video inline, without opening the full-size viewer |
| c | Copy the highlighted photo or video |
| s | Save the highlighted photo or video to your downloads directory |
| x | Open the highlighted photo or video in your own application, even while in-window playback is available |
| r | Reply to the highlighted message |
| e | React to the highlighted message |
| E | Edit the highlighted message, if it is your own, text-only and already sent |
| d | Delete the highlighted message |
| o | Open the highlighted message's link, if it has one |
| p | Go to the message it replies to, if it is one |
| t | Retry the highlighted message, if it failed to send |
| v | Vote in the highlighted message's poll, if it carries an open one |
| h | Back to the list |

A video sent as a silent, looping "GIF" plays inline, muted and looping, as soon as it downloads, the same as a genuine .gif file attached as a document or image; an ordinary video stays a thumbnail until clicked (or Space on the highlighted message), then plays in place with play/pause, a draggable seek bar and a mute button. Either kind stops playing once it scrolls out of view or the window loses focus. Hovering a photo or video shows copy, save and open-externally buttons alongside react, reply and delete; the same three actions have their own keys above, also shown in the highlighted message's own key-hint row while it carries a photo or video. In-window video playback needs the optional QtMultimedia module Omarchy's own packages install; without it, an ordinary video (and a "GIF" that is really a silent video, as every WhatsApp or Telegram one is) falls back to opening externally as it always did, while a genuine .gif file still animates in place, with no need for that module at all.

The highlight starts on the newest message when the conversation opens or when you leave the composer with Esc. The composer shows which mode it is in: dimmed, with an "i to write" hint, while scrolling; full contrast, with a "Writing · Esc to stop" hint, once it has focus.

| Keys | Does |
| --- | --- |
| Enter | Send, or save an edit in progress |
| ↑, in an empty composer | Load your most recent editable sent message for editing |
| Shift+Enter or Ctrl+J | Start a new line instead of sending |
| Ctrl+V or Shift+Insert | Paste: a clipboard image as an attachment, or otherwise its text at the cursor |
| Ctrl+. | Open spelling suggestions for the misspelled word the caret is in |
| Ctrl+L, or the clock button beside Send | Send later (shown in the footer's key hints while writing) |
| Esc | While editing, cancel and restore the composer to what it held before |

Alt+Shift+↓ / ↑ still jump to the next / previous unread conversation while writing, landing there in writing mode too (see Global); Ctrl+J means a new line here instead.

**Editing a sent message**: press ↑ in an empty composer, or E on a highlighted message, to load your own most recently sent text-only message into the composer, with a banner reading "Editing message · Esc to cancel". Enter saves the change through the service; Esc cancels and restores whatever the composer held before. Only a message you sent, with no attachment, that the service has already confirmed can be edited.

**Send later** (Ctrl+L, the clock button beside Send, or the command palette): queues whatever text is in the composer to send at a chosen time instead of right away. The prompt lists six named choices before anything is typed - In 5 minutes, In 30 minutes, In 1 hour, Tonight, Tomorrow morning, Monday morning - narrowed by whatever is typed, or type a custom time the same way **Snooze until…** does: a duration (`2h`, `30m`), a clock time (`18:00`) or a weekday and clock time (`mon 9:00`). The helper sends it at that time even if the window is closed, or sends it as soon as it next starts if that time already passed while it was not running. Text only in this first version; nothing happens if an attachment is pending, which is also why the clock button stays disabled with no text typed. A queued message shows in its own chat, above the composer, with a clock mark and "Sends at …"; its own buttons send it now, load it back into the composer to edit (its text and time, through the same Ctrl+L prompt), or cancel it outright - each of those three also reachable from the keyboard, with j/k and Enter/e/d (see Open conversation above), or from the command palette as **Send scheduled message now**, **Edit scheduled message** and **Cancel scheduled message**, which act at once on the open chat's only queued message, or offer a picker of its own when it has more than one. Loading one back in to edit shows a banner reading "Editing scheduled message · Esc to cancel", the same as editing a sent message does; change the text, then press Ctrl+L to pick its new time, or Esc to cancel and leave it queued exactly as it was. **Scheduled messages** (command palette only) lists every message still queued, across every conversation; picking one opens its chat. A send that fails once its time comes is retried automatically, exactly like any other failed send.

### Voting in a poll

v, on a highlighted message with an open poll, moves the highlight into its options instead of the message list.

| Keys | Does |
| --- | --- |
| j / k, ↓ / ↑ | Move the highlighted option |
| Space | Check or uncheck the highlighted option in a multiple-choice poll; in a single-choice poll, selects just that option |
| Enter | Cast the vote: whatever is checked, or the highlighted option alone if nothing was |
| Esc | Cancel without voting |

Clicking an option votes for it directly, without opening vote mode first. A closed poll shows its results but takes no clicks and has no vote mode.

### @-mention picker

Typing "@" in a group conversation opens a picker of the group's members, filtered as you keep typing their name. It closes on its own once the query no longer matches an "@name" in progress.

| Keys | Does |
| --- | --- |
| ↓ / ↑ | Move the highlighted member |
| Tab or Enter | Insert the highlighted member's name as a mention |
| Esc | Close the picker without inserting, staying in the composer |

A message that mentions you is shown with a subtle highlight and an "@" mark.

### Spelling suggestions picker

Misspelled English words are underlined as you type (the "Spell check" plugin setting, on by default; "Spelling dictionary" picks British, American or automatic from this computer's locale). Ctrl+. opens suggestions for the word the caret is in; right-clicking a flagged word opens the same picker for it directly.

| Keys | Does |
| --- | --- |
| ↓ / ↑ | Move the highlighted suggestion |
| Tab or Enter | Replace the word with the highlighted suggestion |
| a | Add the word to your personal dictionary |
| i | Ignore the word, for this session only |
| Esc | Close the picker without changing anything |

## Adding an account

The service chooser, shown when more than one service is offered, and the QR and phone steps all work without the mouse or Tab.

| Keys | Does |
| --- | --- |
| j / k, ↓ / ↑ | Move the highlighted service |
| Enter | Choose the highlighted service |
| t / w / s | Jump straight to Telegram / WhatsApp / Signal |
| p | At the QR step, use a phone number instead |
| q | At the phone step, go back to the QR code |
| Esc | At the phone step, back to the QR code, or cancels setup instead if no QR code has been cached yet; anywhere else, cancel setup |

## Removing an account

| Keys | Does |
| --- | --- |
| j / k, ↓ / ↑ | Move the highlighted account |
| 1-9 | Jump straight to that account |
| Enter or y | Remove the highlighted account; while Cancel (the default) is highlighted, closes the question instead, the same as n or Esc |
| n or Esc | Cancel without removing anything |

## Renaming an account

"Rename account" in the command palette (Ctrl+/) sets an account's display name, such as "Personal WhatsApp", shown instead of its plain name wherever it is identified: the rail, the conversation list and the conversation header, once more than one account exists. With more than one account, it asks which one first, the same list "Removing an account" uses; with only one, it goes straight to the alias field.

| Keys | Does |
| --- | --- |
| j / k, ↓ / ↑ | Move the highlighted account |
| 1-9 | Jump straight to that account |
| Enter | Choose the highlighted account; while Cancel (the default) is highlighted, closes the dialog instead, the same as n or Esc |
| n or Esc | Cancel without renaming anything |

At the alias field, Enter saves it; leaving it empty clears the alias and falls back to the account's plain name. Esc cancels without changing anything.

## What's new

"What's new" in the command palette (Ctrl+/) lists big changes release by release, newest first, each as a short line in your own words rather than commit messages. After an update, the window also shows a quiet, one-time hint pointing at this list; it never shows twice for the same update, and never shows at all on a fresh install.

| Keys | Does |
| --- | --- |
| j / k, ↓ / ↑ | Scroll to the next / previous release |
| Esc | Close |

## Closing the window

Ctrl+W asks whether to keep OmaMessenger running in the background or quit.

| Keys | Does |
| --- | --- |
| h / l, ← / → | Move the highlight between Cancel, Quit and Keep in background |
| Enter | Choose the highlighted answer (Keep in background by default) |
| c / q / k | Cancel / Quit / Keep in background, straight away |
| Esc | Cancel |

## Deleting a message

d, on a highlighted message, asks whether to delete it. Your own messages offer deleting for everyone; any message offers deleting for you only.

| Keys | Does |
| --- | --- |
| h / l, ← / → | Move the highlight between the choices on offer |
| Enter | Choose the highlighted answer (Cancel by default) |
| e / m / n | Delete for everyone (your own messages only) / delete for me / cancel, straight away |
| Esc | Cancel |

## Opening a risky file

Opening a received file the helper found to be active or executable content - a web page, a vector image carrying a script, or anything it could not confirm safe - asks first, rather than handing it straight to your own application. Save to Downloads is the default, so a stray Enter never runs anything; it still shows up even for a file your own application would otherwise just open. Because this question can appear on its own, once a download finishes, it ignores every keyboard answer for a brief moment after it appears, so a reply already being typed can never answer it by accident; clicking one of its own buttons always answers at once.

| Keys | Does |
| --- | --- |
| Enter or s | Save to Downloads instead of opening it (the default) |
| y | Open anyway |
| n or Esc | Cancel |

## Opening a mismatched link

Opening a link whose own visible text does not read as the same destination as where it actually goes - a sender's own formatting can show one piece of text while linking somewhere else entirely - asks first, showing the real target in full. Cancel is the default, so a stray Enter never follows it; a plain link whose text is its own URL, or one from a link preview card, opens straight away as before.

| Keys | Does |
| --- | --- |
| Enter or n | Cancel (the default) |
| c | Copy the real link instead of opening it |
| y | Open anyway |
| Esc | Cancel |

## Media viewer

Clicking a photo, or pressing Enter on a highlighted photo, opens it inside the window, sized to fit. A video or "GIF" video never opens this viewer from a click or Enter: both just toggle its inline playback instead (see Open conversation above). A real .gif *file* (not a service's "animated video" flag) still animates in place inline, with no click needed and no viewer of its own either.

| Keys | Does |
| --- | --- |
| ← / → | Previous / next photo in the conversation |
| o | Open in your own application |

**Open in your own application** (o) opens the photo in your own application and leaves the in-app view; a plain file always opens externally, since it has no in-app view of its own.

## Remapping keys

Every shortcut above is a default; override one by editing `keys.conf` in `$XDG_CONFIG_HOME/omamessenger` (or `~/.config/omamessenger` when `XDG_CONFIG_HOME` is not set). The command palette's **Open key bindings file** creates it, pre-filled with every action and its default keys as commented-out lines, and opens it in your own editor. It does not exist until you ask for it, and nothing here ever touches `~/.config/omarchy`.

The format is one override per line:

```
action.name = Key[, Key…]
```

- `#` starts a whole-line comment; blank lines are ignored
- a key is written the way this file's own template shows it, such as `Ctrl+J`, `Alt+Shift+Down` or a bare letter like `g`; a bare uppercase letter means Shift
- several keys for one action are comma-separated: `unread.next = Ctrl+J, Alt+Shift+Down`
- an override *replaces* that action's default keys; it does not add to them

The file is re-read automatically whenever you save it; no restart needed. An unknown action name or a key OmaMessenger cannot parse is reported, not fatal: that one line is ignored and everything else in the file still applies. If two actions end up wanting the same key in the same context, that is reported too, and whichever side you actually overrode reverts to its default; if the other side was never touched, there is only the one line to revert, so only your own override changes, not the one you didn't write. The command palette, the footer's key hints and a highlighted message's own key-hint row all show the effective keys, overrides included - though a few hardcoded hints elsewhere (toast and banner text such as "u to undo", "Esc to cancel", or a dialog's own mnemonic buttons) always show the default key, regardless of any override.

The command palette's **Show key bindings** lists every effective binding by context, marking which are overridden by `keys.conf` and showing any conflicts or errors from the file. For a bug report, or anywhere outside the running shell, `make keys` prints the same listing from a checkout of this repository, reading the same file.
