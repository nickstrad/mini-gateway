-- requires: bench.csv pos and rep
-- Interleaving: every rep of a benchmark runs each arm exactly once, in consecutive positions, reps in order; every run records
-- the integer order seed, one per benchmark of several arms. An empty manifest is a row. Zero rows is a pass.
SELECT bench, rep, detail FROM interleave
UNION ALL
SELECT '', -1, 'bench.csv names no run' WHERE NOT EXISTS (SELECT 1 FROM r)
ORDER BY bench, rep;
