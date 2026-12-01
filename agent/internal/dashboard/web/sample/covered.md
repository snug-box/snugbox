# Candidate plan check

**supported** · independent follow-up

The candidate covered the observed workload under the frozen constraints.

| Evidence | Observation |
| --- | --- |
| Candidate | example/backup-4 |
| Usable RAM | 3584.00 MiB |
| Frozen requirement | 3072.00 MiB |
| Baseline | 2026-10-25T01:00:00Z to 2026-11-08T01:00:00Z, high confidence at 100.0% coverage |
| Evidence cutoff | 2026-11-08T01:00:00Z |
| Critical window | 2026-11-08T02:00:00Z to 2026-11-08T02:02:00Z (UTC) |
| Workload | selected workload (identifier redacted). Synchronized samples of the requested workload identity. |
| Coverage | 12 of 12 expected samples (100.0%) |
| Worst supported minute | 2026-11-08T02:01:00Z to 2026-11-08T02:02:00Z |
| Required RAM | 3083.00 MiB |
| Margin | +501.00 MiB |
| Deciding interval | 2026-11-08T02:01:00Z to 2026-11-08T02:02:00Z |
| Model and catalogue | sizing-v1.minute-v1, bundled prices checked 2026-11-01 |

Workloads observed at this timestamp. Services identify units and process groups identify programs.

- Workload 1 (group) used 2560.00 MiB hard memory.
- Workload 2 (service) used 10.00 MiB hard memory.

## Remaining unknowns

- Database performance with a smaller cache is unmeasured.
- Disk and transfer constraints use the frozen observations.

Attach the local report to the proposed change and review the remaining unknowns.
