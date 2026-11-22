import { styled, TextField, TextFieldProps } from "@mui/material";
import { ReactNode, useCallback } from "react";
import { FileType } from "../../../api/explorer.ts";
import { useAppDispatch } from "../../../redux/hooks.ts";
import { selectPath } from "../../../redux/thunks/dialog.ts";
import FileBadge from "../../FileManager/FileBadge.tsx";

export interface PathSelectorFormProps {
  path: string;
  label?: string;
  onChange: (path: string) => void;
  variant?: string;
  textFieldProps?: TextFieldProps;
  allowedFs?: string[];
  /** Let the picker accept a single file as well as a folder. */
  allowFile?: boolean;
  /** Shown before a path is chosen, so the field still looks like a file input. */
  placeholderIcon?: ReactNode;
}

export const StyledTextField = styled(TextField)({
  "& .MuiInputBase-root": {
    paddingLeft: "8px",
    cursor: "pointer",
  },
  "& .MuiOutlinedInput-input": {
    paddingLeft: "8px",
    cursor: "pointer",
  },
});

export const PathSelectorForm = ({
  path,
  onChange,
  label,
  variant,
  allowFile,
  placeholderIcon,
  textFieldProps,
}: PathSelectorFormProps) => {
  const dispatch = useAppDispatch();
  const onClick = useCallback(() => {
    dispatch(selectPath(variant ?? "saveTo", path, allowFile))
      .then((path) => {
        onChange(path);
      })
      .catch(() => undefined);
  }, [allowFile, dispatch, onChange, path, variant]);

  // CrUri throws on an empty path, so the "nothing selected yet" case must not
  // render the FileBadge: it would crash every caller that starts with no value.
  if (!path) {
    return (
      <StyledTextField
        onClick={onClick}
        variant="outlined"
        label={label}
        fullWidth
        {...textFieldProps}
        InputProps={{
          readOnly: true,
          startAdornment: placeholderIcon,
          ...(textFieldProps?.InputProps ?? {}),
        }}
      />
    );
  }

  return (
    <StyledTextField
      onClick={onClick}
      variant="outlined"
      InputProps={{
        readOnly: true,
        startAdornment: <FileBadge simplifiedFile={{ path, type: FileType.folder }} clickable={false} />,
      }}
      label={label}
      fullWidth
      {...textFieldProps}
    />
  );
};
