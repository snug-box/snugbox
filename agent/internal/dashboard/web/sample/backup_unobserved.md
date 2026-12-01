# Candidate plan check

**more observation needed** · independent follow-up

The requested workload has no verified run in this window.

| Evidence | Observation |
| --- | --- |
| Candidate | example/backup-4 |
| Usable RAM | 3584.00 MiB |
| Frozen requirement | 3072.00 MiB |
| Baseline | 2026-10-25T01:00:00Z to 2026-11-08T01:00:00Z, high confidence at 100.0% coverage |
| Evidence cutoff | 2026-11-08T01:00:00Z |
| Critical window | 2026-11-08T02:00:00Z to 2026-11-08T02:02:00Z (UTC) |
| Workload | selected workload (identifier redacted). No retained observation verifies the requested workload. |
| Coverage | 12 of 12 expected samples (100.0%) |
| Worst supported minute | 2026-11-08T02:00:00Z to 2026-11-08T02:01:00Z |
| Required RAM | 3072.00 MiB |
| Margin | +512.00 MiB |
| Deciding interval | 2026-11-08T02:00:00Z to 2026-11-08T02:01:00Z |
| Model and catalogue | sizing-v1.minute-v1, bundled prices checked 2026-11-01 |

Workloads observed at this timestamp. Services identify units and process groups identify programs.

- Workload 1 (group) used 2560.00 MiB hard memory.

## Remaining unknowns

- Database performance with a smaller cache is unmeasured.
- Disk and transfer constraints use the frozen observations.

Check again after the critical window and the next watcher checkpoint.
