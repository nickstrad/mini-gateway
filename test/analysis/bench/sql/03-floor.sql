-- requires: the per-run values of 02-arms.sql for the baseline arm and its A/A copy
-- The A/A noise floor per benchmark and metric: F = |median(A/A arm) - median(baseline)|, and F as a share of the baseline.
SELECT bench, metric, baseline_arm, aa_arm, x::BIGINT AS baseline, x_aa::BIGINT AS aa, floor::BIGINT AS floor, round(floor_ratio, 3) AS floor_ratio,
       x_runs, aa_runs, x_lo, x_hi, aa_lo, aa_hi
FROM floor ORDER BY bench, metric;
