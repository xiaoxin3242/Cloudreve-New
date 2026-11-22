import { InputAdornment, TextField, Typography } from "@mui/material";

export interface ShortLinkUrlFieldProps {
  /** Full URL of the link; the immutable prefix is derived from it. */
  url: string;
  slug: string;
  /**
   * Slug that is currently stored on the server. The visible prefix is derived
   * from it, so clearing or retyping the field never turns the old slug into
   * part of the prefix.
   */
  originalSlug?: string;
  onChange: (slug: string) => void;
  label: string;
  disabled?: boolean;
  error?: boolean;
  helperText?: string;
}

// The site (or dedicated short domain) and the route prefix never change for an
// existing link, so they are shown as a fixed adornment instead of asking the
// user to type the whole URL again.
const prefixOf = (url: string, anchorSlug: string) =>
  anchorSlug && url.endsWith(`/${anchorSlug}`) ? url.slice(0, url.length - anchorSlug.length) : url;

/**
 * Edits the custom part of a short link while showing the fixed prefix in
 * front of the input, which makes it obvious what the field is for.
 */
export const ShortLinkUrlField = ({
  url,
  slug,
  originalSlug,
  onChange,
  label,
  disabled,
  error,
  helperText,
}: ShortLinkUrlFieldProps) => {
  const prefix = prefixOf(url, originalSlug || slug);
  return (
    <TextField
      size="small"
      label={label}
      value={slug}
      onChange={(e) => onChange(e.target.value)}
      disabled={disabled}
      error={error}
      helperText={helperText}
      fullWidth
      InputProps={{
        startAdornment: (
          <InputAdornment position="start" sx={{ maxWidth: "55%" }}>
            <Typography variant="body2" color="text.secondary" noWrap title={prefix}>
              {prefix}
            </Typography>
          </InputAdornment>
        ),
      }}
    />
  );
};