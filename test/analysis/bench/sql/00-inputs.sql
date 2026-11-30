-- requires: bench.csv, the margins file, every run directory the manifest names, run_values for every margins metric, exact_values
--   for every required_exact row
-- Fail closed: a declared arm with no run, an arm short of valid runs, a named run directory with no files, a margins metric
-- with no value, a main-campaign row whose margins commit is not one 40-digit commit id shared by the whole campaign, a rep that is
-- not one interleaved block or a benchmark without one recorded order seed, a benchmark without margins, two margins rows for the
-- same comparison, TLS runs without one key type, a valid run without a value its headline table needs, a manifest row without a
-- run directory, and an empty manifest. Zero rows is a pass.
SELECT problem, bench, arm, detail FROM problems ORDER BY problem, bench, arm, detail;
