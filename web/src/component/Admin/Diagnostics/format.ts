const pad = (value: number) => value.toString().padStart(2, "0");

/**
 * Fixed-width local time for the admin tables. The browser locale would add a
 * comma and change the width from viewer to viewer, which misaligns the column.
 */
export const formatDiagnosticTime = (iso: string) => {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso;
  }
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(
    date.getHours(),
  )}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
};
