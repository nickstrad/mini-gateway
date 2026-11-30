-- requires: 02-arms.sql, 03-floor.sql, the margins file
-- One verdict per margins row, first match wins: fewer valid runs than declared in any of the three arms -> invalid; margin M =
-- margin_ratio x baseline median <= 2 F -> inconclusive; |y - x| < M -> no difference; the difference in the declared direction
-- (higher, lower, or for not-higher a lower y) -> in our favour; otherwise against.
SELECT bench, metric, baseline_arm, candidate_arm, direction, verdict, x::BIGINT AS baseline, y::BIGINT AS candidate, round(ratio, 3) AS ratio,
       diff::BIGINT AS diff, margin::BIGINT AS margin, floor::BIGINT AS floor, x_runs, y_runs, aa_runs, x_lo, x_hi, y_lo, y_hi, x_worst, y_worst, claim
FROM verdicts ORDER BY bench, metric, candidate_arm;
