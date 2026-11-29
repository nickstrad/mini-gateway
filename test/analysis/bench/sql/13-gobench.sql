-- requires: 02-arms.sql medians, exact_stats medians
-- Go benchmark text format (testing package rules): one line per benchmark and arm, name Benchmark<Id>/<arm>, iteration count 1,
-- then value-unit pairs: the median over valid runs of each metric. benchstat can read it; it is never a gate.
WITH vals AS (
  SELECT bench, arm, metric, med FROM arm_stats
  UNION ALL SELECT bench, arm, metric, med FROM exact_stats
    WHERE metric IN ('backends_peak', 'connected', 'refused_at_connect', 'hot_reads', 'zipf_reads', 'quiet_ok', 'flooder_shed_share_ppm', 'goodput_per_s'))
SELECT 'Benchmark' || upper(bench[1]) || bench[2:] || '/' || arm || ' 1 '
       || string_agg(round(med)::BIGINT || ' ' || replace(metric, '_', '-'), ' ' ORDER BY metric)
FROM vals WHERE med IS NOT NULL GROUP BY bench, arm ORDER BY bench, arm;
