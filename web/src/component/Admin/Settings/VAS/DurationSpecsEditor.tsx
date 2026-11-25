import {
  Box,
  FormControl,
  FormControlLabel,
  IconButton,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Typography,
} from "@mui/material";
import { useCallback } from "react";
import { useTranslation } from "react-i18next";
import {
  DenseFilledTextField,
  SecondaryButton,
  StyledTableContainerPaper,
} from "../../../Common/StyledComponents";
import Add from "../../../Icons/Add";
import Delete from "../../../Icons/Delete";
import { formatPrice } from "../../../../util";
import { discountedSpecPrice } from "../../../../api/site";
import { ProductSpec } from "./types";

export interface DurationSpecsEditorProps {
  enabled: boolean;
  onEnabledChange: (enabled: boolean) => void;
  discount: number;
  onDiscountChange: (discount: number) => void;
  specs: ProductSpec[];
  onSpecsChange: (specs: ProductSpec[]) => void;
  currencySymbol: string;
  currencyUnit: number;
}

/**
 * Editor for a product's optional purchasable duration specs ("31 days /
 * monthly", "365 days / yearly"...). Specs replace the legacy "quantity ×
 * base duration" purchase dialog and are priced server-side.
 */
const DurationSpecsEditor = ({
  enabled,
  onEnabledChange,
  discount,
  onDiscountChange,
  specs,
  onSpecsChange,
  currencySymbol,
  currencyUnit,
}: DurationSpecsEditorProps) => {
  const { t } = useTranslation("dashboard");
  const discountActive = discount > 0 && discount < 100;

  const updateSpec = useCallback(
    (index: number, patch: Partial<ProductSpec>) => {
      onSpecsChange(specs.map((spec, i) => (i === index ? { ...spec, ...patch } : spec)));
    },
    [onSpecsChange, specs],
  );

  const removeSpec = useCallback(
    (index: number) => {
      onSpecsChange(specs.filter((_, i) => i !== index));
    },
    [onSpecsChange, specs],
  );

  const addSpec = useCallback(() => {
    onSpecsChange([...specs, { days: 31, label: "", price: 0 }]);
  }, [onSpecsChange, specs]);

  return (
    <Box sx={{ display: "flex", flexDirection: "column", gap: 1.5 }}>
      <FormControl>
        <FormControlLabel
          control={<Switch checked={enabled} onChange={(e) => onEnabledChange(e.target.checked)} />}
          label={t("settings.durationSpecs")}
        />
        <Typography variant="caption" color="text.secondary">
          {t("settings.durationSpecsHelp")}
        </Typography>
      </FormControl>
      {enabled && (
        <>
          <FormControl fullWidth>
            <DenseFilledTextField
              label={t("settings.discountRate")}
              value={discount || ""}
              type="number"
              onChange={(e) => onDiscountChange(parseInt(e.target.value) || 0)}
              inputProps={{ min: 1, max: 99 }}
            />
            <Typography variant="caption" color="text.secondary" sx={{ mt: 1 }}>
              {discountActive
                ? `${t("settings.discountRateHelp")}（${t("settings.discountExample", {
                    original: formatPrice(currencySymbol, 1500, currencyUnit),
                    discounted: formatPrice(currencySymbol, discountedSpecPrice(1500, discount), currencyUnit),
                  })}）`
                : t("settings.discountRateHelp")}
            </Typography>
          </FormControl>
          <TableContainer component={StyledTableContainerPaper} sx={{ overflowX: "auto" }}>
            <Table size="small" sx={{ minWidth: 480 }}>
              <TableHead>
                <TableRow>
                  <TableCell sx={{ width: 90 }}>{t("settings.specDays")}</TableCell>
                  <TableCell>{t("settings.specLabel")}</TableCell>
                  <TableCell sx={{ width: 110 }}>{t("settings.specListPrice")}</TableCell>
                  <TableCell sx={{ width: 130 }}>{t("settings.specPointsPrice")}</TableCell>
                  <TableCell sx={{ width: 48 }} />
                </TableRow>
              </TableHead>
              <TableBody>
                {specs.map((spec, index) => (
                  <TableRow key={index}>
                    <TableCell>
                      <DenseFilledTextField
                        value={spec.days || ""}
                        type="number"
                        inputProps={{ min: 1, max: 36500 }}
                        required
                        fullWidth
                        onChange={(e) => updateSpec(index, { days: parseInt(e.target.value) || 0 })}
                      />
                    </TableCell>
                    <TableCell>
                      <DenseFilledTextField
                        value={spec.label ?? ""}
                        placeholder={t("settings.specLabelPlaceholder", { num: spec.days })}
                        fullWidth
                        onChange={(e) => updateSpec(index, { label: e.target.value })}
                      />
                    </TableCell>
                    <TableCell>
                      <DenseFilledTextField
                        value={spec.price || ""}
                        type="number"
                        inputProps={{ min: 1 }}
                        required
                        fullWidth
                        onChange={(e) => updateSpec(index, { price: parseInt(e.target.value) || 0 })}
                      />
                      {discountActive && spec.price > 0 && (
                        <Typography variant="caption" color="primary">
                          → {formatPrice(currencySymbol, discountedSpecPrice(spec.price, discount), currencyUnit)}
                        </Typography>
                      )}
                    </TableCell>
                    <TableCell>
                      <DenseFilledTextField
                        value={spec.points ?? ""}
                        type="number"
                        inputProps={{ min: 1 }}
                        fullWidth
                        onChange={(e) =>
                          updateSpec(index, { points: parseInt(e.target.value) || undefined })
                        }
                      />
                    </TableCell>
                    <TableCell>
                      <IconButton size="small" onClick={() => removeSpec(index)}>
                        <Delete fontSize="small" />
                      </IconButton>
                    </TableCell>
                  </TableRow>
                ))}
                {specs.length === 0 && (
                  <TableRow>
                    <TableCell colSpan={5} align="center">
                      <Typography variant="caption" color="text.secondary">
                        {t("application:setting.listEmpty")}
                      </Typography>
                    </TableCell>
                  </TableRow>
                )}
              </TableBody>
            </Table>
          </TableContainer>
          <Box>
            <SecondaryButton variant="contained" startIcon={<Add />} onClick={addSpec}>
              {t("settings.addSpec")}
            </SecondaryButton>
            <Typography variant="caption" color="text.secondary" sx={{ display: "block", mt: 1 }}>
              {t("settings.specsSubmitHelp")}
            </Typography>
          </Box>
        </>
      )}
    </Box>
  );
};

export default DurationSpecsEditor;
