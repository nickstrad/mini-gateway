-- requires: bench.csv pos and rep
-- Interleaving: every rep of a benchmark runs each arm exactly once, in consecutive positions, reps in order. Zero rows is a pass.
SELECT bench, rep, detail FROM interleave ORDER BY bench, rep;
