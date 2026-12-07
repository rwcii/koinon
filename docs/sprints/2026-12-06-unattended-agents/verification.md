# Agents work without a person at the pane — verification

## Baseline, 2026-12-06 (develop 3a814413, installed v0.13.9)

| Measure | Value | Command or source |
| --- | --- | --- |
| Daemon CPU | 3 h 51 min CPU in 20 h 5 min run time (19% of one core) | `ps -o pcpu,etime,cputime -C koinon` |
| Fixed tokens per session, before the guide | about 14.2k (bytes / 4) | #958 area C |
| Guide, per family | 40.5 to 42.9 KB (about 10.4k tokens) | `koinon guide --agent FAMILY \| wc -c` |
| One managed cycle | about 28.6k tokens (estimate) | #958 area C |
| `internal/core` race tests | over 30 min on three full runs | #905 |

## Results

Each chunk adds its measurement and its live check here.
