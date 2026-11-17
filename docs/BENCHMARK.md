# OmaMessenger benchmark

Memory and CPU use of OmaMessenger next to Telegram Desktop, Signal
Desktop and WhatsApp Web, measured on this machine. Rerun it with:

    make benchmark

Close Chromium and any other heavy application first: the script refuses
to start otherwise, since it also restarts omarchy-shell and opens
Telegram Desktop, Signal Desktop and a Chromium window of its own. A
Signal Desktop already running is never touched; the script refuses to
start instead of reusing or killing it.

Method: scripts/run-benchmark.sh drives scripts/benchmark.sh, which reads
/proc/<pid>/status and /proc/<pid>/stat after a settle period and reports
the median of several samples. "Own memory" is RssAnon plus swap: the
process's own anonymous pages, leaving out memory it shares with other
processes. PSS would be fairer for shared libraries, but reading another
process's /proc/<pid>/smaps_rollup needs ptrace access that Yama's
default scope only grants to its parent.

## Results

- Date: 2026-11-17T22:22Z
- Kernel: 7.2.5-3-omarchy
- Omarchy: 4.0.4-1
- Qt: 6.11.2-3
- Samples: median of 3, 10s apart, after a 20s settle
- WhatsApp Web: signed out, in a disposable profile (set BENCH_WHATSAPP_PROFILE=1 to measure your logged-in profile instead)
- Signal Desktop: measured

| Process | RSS (MiB) | Own memory, RAM + swap (MiB) | CPU (%) | Context switches/s |
| --- | ---: | ---: | ---: | ---: |
| Shell, window closed | 414.9 | 247.7 | 0.00 | 2.6 |
| Shell, window open | 444.1 | 273.3 | 0.00 | 2.0 |
| OmaMessenger window (open minus closed) | 29.2 | 25.6 | 0.00 | -0.6 |
| OmaMessenger helper | 69.1 | 21.2 | 0.00 | 0.0 |
| OmaMessenger total (window plus helper) | 98.3 | 46.8 | 0.00 | -0.6 |
| Telegram Desktop | 659.0 | 360.6 | 0.10 | 1.7 |
| Signal Desktop | 991.2 | 361.4 | 0.20 | 2.1 |
| WhatsApp Web | 1320.8 | 450.3 | 1.40 | 31.0 |
