-- Perfetto trace_processor_shell query exporting Android SurfaceFlinger
-- FrameTimeline metrics joined with main-thread Java UI (Choreographer#doFrame)
-- and RenderThread/GPU (DrawFrame) durations for tools/perfcheck.
--
-- Usage:
--   trace_processor_shell trace.pftrace -Q frametimeline.sql > frametimeline.csv
--   go run ./tools/perfcheck ingest -format frametimeline \
--     -profile android-device-120hz -workload list-variable-fling \
--     -input frametimeline.csv -out trace.json
--
-- perfcheck capture-android replaces {{PACKAGE}} with the target Android
-- package name (default: dev.nsgo.gallery.nsgotest). When running this
-- file manually, replace {{PACKAGE}} with the profiled package name.
WITH target_process AS (
  SELECT upid
  FROM process
  WHERE name = '{{PACKAGE}}'
),
actual_frames AS (
  SELECT
    a.id,
    a.upid,
    CAST(a.name AS INTEGER) AS vsync_id,
    a.ts AS actual_start_ns,
    a.ts + a.dur AS actual_end_ns,
    a.jank_type,
    a.present_type
  FROM actual_frame_timeline_slice a
  JOIN target_process p ON a.upid = p.upid
  WHERE a.dur > 0
),
expected_frames AS (
  SELECT
    e.upid,
    CAST(e.name AS INTEGER) AS vsync_id,
    e.ts AS intended_vsync_ns,
    e.ts + e.dur AS deadline_ns
  FROM expected_frame_timeline_slice e
  JOIN target_process p ON e.upid = p.upid
  WHERE e.dur > 0
),
ui_slices AS (
  SELECT
    t.upid,
    s.ts,
    s.ts + s.dur AS end_ts,
    s.dur
  FROM slice s
  JOIN thread_track tt ON s.track_id = tt.id
  JOIN thread t ON tt.utid = t.utid
  JOIN target_process p ON t.upid = p.upid
  WHERE t.is_main_thread = 1
    AND s.name LIKE 'Choreographer#doFrame%'
    AND s.dur > 0
),
gpu_slices AS (
  SELECT
    t.upid,
    s.ts,
    s.ts + s.dur AS end_ts,
    s.dur
  FROM slice s
  JOIN thread_track tt ON s.track_id = tt.id
  JOIN thread t ON tt.utid = t.utid
  JOIN target_process p ON t.upid = p.upid
  WHERE t.name = 'RenderThread'
    AND (s.name = 'DrawFrame' OR s.name LIKE 'DrawFrame %')
    AND s.dur > 0
)
SELECT
  a.vsync_id AS vsync_id,
  COALESCE(e.intended_vsync_ns, a.actual_start_ns) AS intended_vsync_ns,
  a.actual_start_ns AS actual_start_ns,
  a.actual_end_ns AS actual_end_ns,
  a.actual_end_ns AS present_time_ns,
  COALESCE(e.deadline_ns, 0) AS deadline_ns,
  COALESCE(a.jank_type, 'None') AS jank_type,
  ROUND(
    (SELECT SUM(u.dur) / 1e6
     FROM ui_slices u
     WHERE u.upid = a.upid
       AND u.ts >= COALESCE(e.intended_vsync_ns, a.actual_start_ns) - 2000000
       AND u.ts <= a.actual_end_ns),
    3
  ) AS java_ui_ms,
  ROUND(
    (SELECT SUM(g.dur) / 1e6
     FROM gpu_slices g
     WHERE g.upid = a.upid
       AND g.ts >= a.actual_start_ns
       AND g.ts <= a.actual_end_ns + 2000000),
    3
  ) AS gpu_ms
FROM actual_frames a
LEFT JOIN expected_frames e
  ON a.upid = e.upid AND a.vsync_id = e.vsync_id
ORDER BY COALESCE(e.intended_vsync_ns, a.actual_start_ns) ASC;
