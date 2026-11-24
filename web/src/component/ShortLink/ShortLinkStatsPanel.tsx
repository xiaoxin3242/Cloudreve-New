import { Alert, Box, LinearProgress, Paper, Stack, ToggleButton, ToggleButtonGroup, Typography } from "@mui/material";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Cell, Legend, Pie, PieChart, ResponsiveContainer, Tooltip } from "recharts";
import {
  getFileShortLinkStats,
  getShortLinkLinkStats,
  ShortLinkStatBucket,
  ShortLinkStatsOfLink,
} from "../../api/shortlink.ts";
import { useAppDispatch } from "../../redux/hooks.ts";
import { sizeToString } from "../../util";

const RANGES = ["24h", "7d", "31d"] as const;
type StatsRange = (typeof RANGES)[number];

const RANGE_DAYS: Record<StatsRange, number> = { "24h": 1, "7d": 7, "31d": 31 };

const RANGE_LABEL: Record<StatsRange, string> = {
  "24h": "shortlink.range24h",
  "7d": "shortlink.range7d",
  "31d": "shortlink.range31d",
};

const PALETTE = [
  "#1f6feb",
  "#2da44e",
  "#d29922",
  "#8250df",
  "#cf222e",
  "#0969da",
  "#6e7781",
  "#bf3989",
  "#1b7c83",
];

export interface ShortLinkStatsPanelProps {
  linkId: number;
  /** Use the admin endpoint; the user endpoint is scoped to the creator. */
  admin?: boolean;
  /** i18n namespace, dashboard for the admin pages and application for users. */
  ns?: "dashboard" | "application";
  /** Preselect the window the surrounding list is showing. */
  initialRange?: string;
}

const ShortLinkStatsPanel = ({ linkId, admin, ns = "dashboard", initialRange }: ShortLinkStatsPanelProps) => {
  const { t } = useTranslation(ns);
  const dispatch = useAppDispatch();

  const [range, setRange] = useState<StatsRange>(
    RANGES.includes(initialRange as StatsRange) ? (initialRange as StatsRange) : "7d",
  );
  const [data, setData] = useState<ShortLinkStatsOfLink | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const requestRef = useRef(0);

  const load = useCallback(() => {
    // Switching the window quickly fires overlapping requests; only the newest
    // one may write, otherwise an older answer overwrites the selected window.
    const seq = ++requestRef.current;
    setLoading(true);
    setError("");
    // The previous numbers stay on screen (dimmed) until the new window lands:
    // clearing them collapses the dialog for a moment on every switch.
    const request = admin ? getShortLinkLinkStats : getFileShortLinkStats;
    dispatch(request(linkId, range))
      .then((res) => {
        if (seq !== requestRef.current) return;
        setData(res ?? null);
      })
      .catch((e) => {
        if (seq !== requestRef.current) return;
        setError(e instanceof Error ? e.message : t("shortlink.loadFailed"));
      })
      .finally(() => {
        if (seq === requestRef.current) setLoading(false);
      });
  }, [admin, dispatch, linkId, range, t]);

  useEffect(load, [load]);

  const labelFor = useCallback((prefix: "device" | "browser", key: string) => t(`shortlink.${prefix}_${key}`), [t]);

  const slices = (buckets: ShortLinkStatBucket[], prefix: "device" | "browser") =>
    buckets.map((bucket) => ({ ...bucket, label: labelFor(prefix, bucket.key) }));

  // The API always sends arrays, but a defensive fallback keeps an older or
  // partially failed response from crashing the whole dialog on `map`.
  const devices = useMemo(() => (data ? slices(data.devices ?? [], "device") : []), [data, labelFor]);
  const browsers = useMemo(() => (data ? slices(data.browsers ?? [], "browser") : []), [data, labelFor]);

  const retentionWarning = data ? RANGE_DAYS[range] > data.retention_days : false;
  // True while the shown numbers still belong to the window that was selected
  // before: they are dimmed so they are not read as the new window's result.
  const stale = !!data && data.range !== range;

  return (
    <Stack spacing={2}>
      {loading && <LinearProgress />}
      <Stack direction="row" alignItems="center" spacing={1} flexWrap="wrap" useFlexGap>
        <Typography variant="body2" color="text.secondary">
          {t("shortlink.visitRange")}
        </Typography>
        <ToggleButtonGroup
          size="small"
          exclusive
          value={range}
          onChange={(_e, value: StatsRange | null) => value && setRange(value)}
        >
          {RANGES.map((item) => (
            <ToggleButton key={item} value={item} sx={{ px: 1.5, py: 0.25 }}>
              {t(RANGE_LABEL[item])}
            </ToggleButton>
          ))}
        </ToggleButtonGroup>
        {data && (
          <Typography variant="caption" color="text.secondary">
            {t("shortlink.rangeSince", { date: new Date(data.since).toLocaleString() })}
          </Typography>
        )}
      </Stack>

      {error && <Alert severity="error">{error}</Alert>}
      {data && !data.collect_visits && <Alert severity="warning">{t("shortlink.statsUnavailable")}</Alert>}

      {data && (
        <Stack
          spacing={2}
          aria-busy={stale || loading}
          sx={{ opacity: stale ? 0.55 : 1, transition: "opacity 120ms linear" }}
        >
          <Box
            sx={{
              display: "grid",
              // Two cards share the width on a phone and the third one spans the
              // row: three stacked cards pushed the pie charts far below the fold.
              gridTemplateColumns: { xs: "repeat(2, 1fr)", sm: "repeat(3, 1fr)" },
              gap: 2,
            }}
          >
            <Paper variant="outlined" sx={{ p: 2 }}>
              <Typography variant="caption" color="text.secondary">
                {t("shortlink.visitsWindow", { range: t(RANGE_LABEL[range]) })}
              </Typography>
              <Typography variant="h6">{data.visits}</Typography>
            </Paper>
            <Paper variant="outlined" sx={{ p: 2 }}>
              <Typography variant="caption" color="text.secondary">
                {t("shortlink.estimatedTraffic")}
              </Typography>
              <Typography variant="h6">{sizeToString(data.estimated_traffic)}</Typography>
              <Typography variant="caption" color="text.secondary">
                {data.estimate_from_hits ? t("shortlink.trafficFromHits") : t("shortlink.trafficHint")}
              </Typography>
            </Paper>
            <Paper variant="outlined" sx={{ p: 2, gridColumn: { xs: "1 / -1", sm: "auto" } }}>
              <Typography variant="caption" color="text.secondary">
                {t("shortlink.fileSize")}
              </Typography>
              <Typography variant="h6">{sizeToString(data.file_size)}</Typography>
              <Typography variant="caption" color="text.secondary">
                {t("shortlink.totalHits")}: {data.hits}
              </Typography>
            </Paper>
          </Box>

          {retentionWarning && (
            <Typography variant="caption" color="warning.main">
              {t("shortlink.retentionLimit", { days: data.retention_days })}
            </Typography>
          )}
          {data.truncated && (
            <Typography variant="caption" color="warning.main">
              {t("shortlink.statsTruncated")}
            </Typography>
          )}

          <Stack direction={{ xs: "column", md: "row" }} spacing={2}>
            {(
              [
                ["device", t("shortlink.deviceStats"), devices],
                ["browser", t("shortlink.browserStats"), browsers],
              ] as const
            ).map(([kind, title, items]) => (
              <Paper
                key={kind}
                variant="outlined"
                sx={{
                  flex: 1,
                  p: 2,
                  // Clicking a pie sector leaves the browser's default focus
                  // ring painted as a black box over the chart (on the wrapper
                  // div or any SVG element inside it). The chart is read-only
                  // with no keyboard interaction, so drop focus outlines and
                  // touch highlights for everything inside this card.
                  "& *": { WebkitTapHighlightColor: "transparent" },
                  "& *:focus, & *:focus-visible": { outline: "none" },
                }}
              >
                <Typography variant="subtitle2" sx={{ mb: 1 }}>
                  {title}
                </Typography>
                {items.length === 0 ? (
                  <Typography variant="body2" color="text.secondary" sx={{ py: 3, textAlign: "center" }}>
                    {t("shortlink.statsEmpty")}
                  </Typography>
                ) : (
                  <ResponsiveContainer width="100%" height={200}>
                    <PieChart>
                      <Pie
                        data={items}
                        dataKey="count"
                        nameKey="label"
                        innerRadius={52}
                        outerRadius={90}
                        paddingAngle={1}
                        isAnimationActive={false}
                      >
                        {items.map((item, index) => (
                          <Cell key={item.key} fill={PALETTE[index % PALETTE.length]} />
                        ))}
                      </Pie>
                      <Tooltip formatter={(value: number, name: string) => [`${value}`, name]} />
                      {/* Extra top margin keeps the legend from crowding the pie. */}
                      <Legend wrapperStyle={{ fontSize: 12, marginTop: 16 }} />
                    </PieChart>
                  </ResponsiveContainer>
                )}
              </Paper>
            ))}
          </Stack>
        </Stack>
      )}
    </Stack>
  );
};

export default ShortLinkStatsPanel;
