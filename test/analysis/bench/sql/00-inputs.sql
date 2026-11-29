-- requires: bench.csv, the margins file, every run directory the manifest names, run_values for every margins metric
-- Fail closed: a declared arm with no run, an arm short of valid runs, a named run directory with no files, a margins metric
-- with no value, a main-campaign row without the margins commit, a rep that is not one interleaved block, a benchmark without margins.
-- Zero rows is a pass.
SELECT problem, bench, arm, detail FROM problems ORDER BY problem, bench, arm, detail;
