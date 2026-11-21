// Checks VoiceNotePlayer: an available player shows a play button, a
// progress bar and an elapsed/total time label and asks for its file as
// soon as it is shown; clicking the button reports "opened" either way;
// a note known to have failed with nothing downloaded shows "Unavailable"
// instead of offering to play nothing; and when the optional QtMultimedia
// player could not load, the whole thing falls back to the same plain
// "open externally" row FileView uses, with the same click behaviour.
import QtQuick
import QtTest
import Quickshell
import "ui/components"
import "Check.js" as Check

ShellRoot {
  id: root

  property var wanted: []
  property var opened: []

  function run(): void {
    if (!root.checkAvailablePlayer()) return;
    if (!root.checkPlayingGlyph()) return;
    if (!root.checkUnplayable()) return;
    if (!root.checkOpensExternallyHint()) return;
    if (!root.checkAutoDownloadBeforePlayFetchDoesNotHintExternal()) return;
    if (!root.checkFallback()) return;
    if (!root.checkAudioFileShowsItsOwnName()) return;

    console.log("PASS VoiceNotePlayer");
    Qt.exit(0);
  }

  // checkAvailablePlayer verifies an available player asks to be
  // downloaded as soon as it is shown, and shows its label, a progress
  // bar and the known duration before anything has played.
  function checkAvailablePlayer(): bool {
    if (root.wanted.indexOf("seen") < 0) return Check.fail("a voice note did not ask to be downloaded once shown");

    const label = Check.find(player, "voiceAccessibleLabel");
    if (!label || label.text !== "Voice message") return Check.fail("voice note has no \"Voice message\" label");

    const time = Check.find(player, "voiceTimeLabel");
    if (time.text !== "0:00 / 0:12") return Check.fail("time label is \"" + time.text + "\", want \"0:00 / 0:12\"");

    const fill = Check.find(player, "voiceProgressFill");
    if (fill.width !== 0) return Check.fail("progress bar is not empty before playback starts");

    const button = Check.find(player, "voicePlayButton");
    if (button.text !== "▶") return Check.fail("play button does not show the play glyph");

    t.mouseClick(button);
    if (root.opened.length !== 1) return Check.fail("clicking the play button did not report \"opened\"");
    return true;
  }

  // checkPlayingGlyph verifies the button and progress bar follow
  // playing, positionMs and durationMs once the caller reports them.
  function checkPlayingGlyph(): bool {
    player.playing = true;
    player.positionMs = 6000;
    player.durationMs = 12000;

    const button = Check.find(player, "voicePlayButton");
    if (button.text !== "⏸") return Check.fail("playing voice note still shows the play glyph");

    const time = Check.find(player, "voiceTimeLabel");
    if (time.text !== "0:06 / 0:12") return Check.fail("time label is \"" + time.text + "\" mid-playback, want \"0:06 / 0:12\"");

    const fill = Check.find(player, "voiceProgressFill");
    const track = fill.parent;
    if (Math.abs(fill.width - track.width / 2) > 1) return Check.fail("progress bar is not half full at the halfway point");

    player.playing = false;
    player.positionMs = 0;
    return true;
  }

  // checkUnplayable verifies a note with a known failed fetch and no
  // downloaded copy disables its button and says so, rather than
  // offering to play nothing, and that the button's tooltip names the
  // failure's safe reason category once one is known.
  function checkUnplayable(): bool {
    player.failed = true;
    player.path = "";

    const button = Check.find(player, "voicePlayButton");
    if (button.enabled) return Check.fail("play button stays enabled for a note known to have failed");
    if (button.tooltipText !== "Unavailable") return Check.fail("tooltip is \"" + button.tooltipText + "\", want plain \"Unavailable\" with no reason known");

    const time = Check.find(player, "voiceTimeLabel");
    if (time.text !== "Unavailable") return Check.fail("time label is \"" + time.text + "\", want \"Unavailable\"");

    player.failedReason = "decrypt";
    if (button.tooltipText !== "Unavailable — could not be verified")
      return Check.fail("tooltip is \"" + button.tooltipText + "\", want the reason named safely");

    player.failed = false;
    player.failedReason = "";
    return true;
  }

  // checkOpensExternallyHint verifies that once a voice note is
  // downloaded but the helper's own verdict says it is not safe to
  // decode in place (playable false), the button still works but its
  // tooltip says it will open externally instead of playing - the
  // sender's claimed file name or kind never decides this, only
  // media.fetch's own playable result does (see docs/decisions.md).
  function checkOpensExternallyHint(): bool {
    player.path = "/tmp/voice-message.ogg";
    player.playable = false;
    player.playKnown = true;

    const button = Check.find(player, "voicePlayButton");
    if (button.tooltipText !== "Open in your own application")
      return Check.fail("tooltip is \"" + button.tooltipText + "\", want the external-open hint for an unplayable, downloaded note");
    if (!button.enabled) return Check.fail("play button is disabled for a downloaded but unplayable note, want it still clickable");

    player.path = "";
    player.playable = true;
    player.playKnown = false;
    return true;
  }

  // checkAutoDownloadBeforePlayFetchDoesNotHintExternal reproduces an
  // auto-downloaded voice note whose ordinary fetch has set path, but
  // whose play fetch (which alone decides playable) has not answered
  // yet: playable sits at its own safe default, false, so without
  // gating on playKnown the button would wrongly claim it opens
  // externally - although clicking it actually starts the real play
  // fetch and plays it in place.
  function checkAutoDownloadBeforePlayFetchDoesNotHintExternal(): bool {
    player.path = "/tmp/voice-message.ogg";
    player.playable = false;
    player.playKnown = false;

    const button = Check.find(player, "voicePlayButton");
    if (button.tooltipText !== "Play voice message")
      return Check.fail("tooltip is \"" + button.tooltipText + "\", want the ordinary play hint while the play verdict is still unknown");

    player.path = "";
    return true;
  }

  // checkFallback verifies that with no in-window player available, the
  // plain "open externally" row shows instead, and clicking it still
  // reports "opened" so the caller can download and open the file.
  function checkFallback(): bool {
    if (Check.find(unavailablePlayer, "voicePlayerRow").visible) return Check.fail("an unavailable player still shows its play button row");
    if (!Check.find(unavailablePlayer, "voiceFallbackRow").visible) return Check.fail("unavailable player does not show the plain \"open\" row");

    const label = root.findText(Check.texts(unavailablePlayer), "Voice message · open");
    if (!label) return Check.fail("unavailable player does not show \"Voice message · open\"");

    root.opened = [];
    t.mouseClick(unavailablePlayer);
    if (root.opened.length !== 1) return Check.fail("clicking the unavailable row did not report \"opened\"");
    return true;
  }

  // checkAudioFileShowsItsOwnName verifies an ordinary audio message
  // (media.kind "audio", not a push-to-talk voice note) shows its own
  // file name and a "Play audio message" tooltip, rather than the
  // voice note's fixed "Voice message" label: both still play through
  // this one player once media.fetch says they are safe to (see
  // VoiceNotePlayer.qml's _isVoiceNote).
  function checkAudioFileShowsItsOwnName(): bool {
    const label = Check.find(audioPlayer, "voiceAccessibleLabel");
    if (!label || label.text !== "song.mp3") return Check.fail("audio file label is \"" + (label ? label.text : "?") + "\", want its own file name");

    const button = Check.find(audioPlayer, "voicePlayButton");
    if (button.tooltipText !== "Play audio message") return Check.fail("audio file tooltip is \"" + button.tooltipText + "\", want \"Play audio message\"");
    return true;
  }

  // findText returns the first node whose text matches exactly.
  function findText(nodes, text) {
    return nodes.find((node) => node.text === text) ?? null;
  }

  FloatingWindow {
    implicitWidth: 400
    implicitHeight: 300
    visible: true

    Column {
      VoiceNotePlayer {
        id: player
        media: ({ kind: "voice", duration: 12, fileName: "voice-message.ogg" })
        available: true
        onWanted: root.wanted.push("seen")
        onOpened: root.opened.push("seen")
      }

      VoiceNotePlayer {
        id: unavailablePlayer
        media: ({ kind: "voice", duration: 12, fileName: "voice-message.ogg" })
        available: false
        onOpened: root.opened.push("seen")
      }

      VoiceNotePlayer {
        id: audioPlayer
        media: ({ kind: "audio", duration: 180, fileName: "song.mp3" })
        available: true
      }
    }
  }

  TestCase {
    id: t
    when: false
  }

  Timer {
    running: true
    interval: 0
    onTriggered: root.run()
  }
}
