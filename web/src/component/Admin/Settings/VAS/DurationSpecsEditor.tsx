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
  Tooltip,
  Typography,
  styled,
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
 * Effective discount of one spec: its own rate wins, including 100 (an
 * explicit "no discount" override), otherwise fall back to the SKU default.
 */
const effectiveDiscount = (spec: ProductSpec, skuDiscount: number): number => {
  if (spec.discount && spec.discount > 0) return spec.discount;
  return skuDiscount && skuDiscount > 0 ? skuDiscount : 100;
};

/**
 * Numeric cells are only ~90px wide. MUI TableCell's default 16px horizontal
 * padding plus the browser's number spinner leaves no room for the digits, so
 * a filled value visibly disappears. The header already uses px:1; applying
 * the same padding to body cells and hiding the spinner restores the usable
 * width. `minWidth: 0` is required because a flex/table child otherwise keeps
 * an intrinsic minimum width and refuses to shrink with its column.
 */
const compactNumberFieldSx = {
  width: "100%",
  minWidth: 0,
  "& input": {
    textAlign: "center" as const,
    appearance: "textfield" as const,
    "&::-webkit-inner-spin-button, &::-webkit-outer-spin-button": {
      WebkitAppearance: "none" as const,
      margin: 0,
    },
  },
};

/**
 * Editor for a product's optional purchasable duration specs ("31 days /
 * monthly", "365 days / yearly"...). Specs replace the legacy "quantity ×
 * base duration" purchase dialog and are priced server-side. Each spec may
 * carry its own discount; the SKU-level discount acts as the default for
 * specs without one.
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
              inputProps={{ min: 1, max: 100 }}
            />
            <Typography variant="caption" color="text.secondary" sx={{ mt: 1 }}>
              {t("settings.discountDefaultHelp")}
            </Typography>
          </FormControl>
          <TableContainer component={StyledTableContainerPaper}>
            <Table size="small" sx={{ minWidth: 900, tableLayout: "fixed" }}>
              <TableHead>
                <TableRow>
                  <TableCell sx={{ width: "10%", px: 1 }}>{t("settings.specDays")}</TableCell>
                  <TableCell sx={{ px: 1 }}>{t("settings.specLabel")}</TableCell>
                  <TableCell sx={{ width: "13%", px: 1 }}>{t("settings.specListPrice")}</TableCell>
                  <TableCell sx={{ width: "10%", px: 1 }}>{t("settings.specDiscount")}</TableCell>
                  <TableCell sx={{ width: "13%", px: 1 }}>{t("settings.specFinalPrice")}</TableCell>
                  <TableCell sx={{ width: "13%", px: 1 }}>{t("settings.specPointsPrice")}</TableCell>
                  <TableCell sx={{ width: "11%", px: 1 }}>{t("promotion.specCashPercent")}</TableCell>
                  <TableCell sx={{ width: "11%", px: 1 }}>{t("promotion.specDaysPercent")}</TableCell>
                  <TableCell sx={{ width: "44px", px: 0.5 }} />
                </TableRow>
              </TableHead>
              <TableBody>
                {specs.map((spec, index) => {
                  const eff = effectiveDiscount(spec, discount);
                  const hasOwn = !!spec.discount && spec.discount > 0;
                  const finalPrice = formatPrice(
                    currencySymbol,
                    spec.price > 0 && eff > 0 && eff < 100 ? discountedSpecPrice(spec.price, eff) : spec.price,
                    currencyUnit,
                  );
                  return (
                    <TableRow key={index} sx={{ height: 52 }}>
                      <TableCell sx={{ px: 1 }}>
                        <DenseFilledTextField
                          value={spec.days || ""}
                          type="number"
                          inputProps={{ min: 1, max: 36500 }}
                          required
                          fullWidth
                          sx={compactNumberFieldSx}
                          onChange={(e) => updateSpec(index, { days: parseInt(e.target.value) || 0 })}
                        />
                      </TableCell>
                      <TableCell sx={{ px: 1 }}>
                        <DenseFilledTextField
                          value={spec.label ?? ""}
                          placeholder={t("settings.specLabelPlaceholder", { num: spec.days })}
                          fullWidth
                          sx={{ width: "100%", minWidth: 0 }}
                          onChange={(e) => updateSpec(index, { label: e.target.value })}
                        />
                      </TableCell>
                      <TableCell sx={{ px: 1 }}>
                        <DenseFilledTextField
                          value={spec.price || ""}
                          type="number"
                          inputProps={{ min: 1 }}
                          required
                          fullWidth
                          sx={compactNumberFieldSx}
                          onChange={(e) => updateSpec(index, { price: parseInt(e.target.value) || 0 })}
                        />
                      </TableCell>
                      <TableCell sx={{ px: 1 }}>
                        <Tooltip
                          title={
                            hasOwn
                              ? spec.discount === 100
                                ? t("settings.specDiscountNone")
                                : t("settings.specDiscountOwn")
                              : discountActive
                                ? t("settings.specDiscountInherit", { num: discount })
                                : t("settings.specDiscountNone")
                          }
                          enterDelay={300}
                        >
                          <Box sx={{ width: "100%", minWidth: 0 }}>
                            <DenseFilledTextField
                              value={spec.discount ?? ""}
                              placeholder={discountActive ? String(discount) : t("settings.specDiscountNone")}
                              type="number"
                              inputProps={{ min: 1, max: 100 }}
                              fullWidth
                              sx={compactNumberFieldSx}
                              onChange={(e) =>
                                updateSpec(index, {
                                  discount: parseInt(e.target.value) || undefined,
                                })
                              }
                            />
                          </Box>
                        </Tooltip>
                      </TableCell>
                      <TableCell sx={{ px: 1 }}>
                        <Tooltip title={finalPrice}>
                          <Typography
                            variant="body2"
                            color={spec.price > 0 && eff > 0 && eff < 100 ? "primary" : "text.secondary"}
                            sx={{ display: "block", whiteSpace: "nowrap", overflow: "hidden", textOverflow: "ellipsis" }}
                          >
                            {finalPrice}
                          </Typography>
                        </Tooltip>
                      </TableCell>
                      <TableCell sx={{ px: 1 }}>
                        <DenseFilledTextField
                          value={spec.points ?? ""}
                          type="number"
                          inputProps={{ min: 1 }}
                          fullWidth
                          sx={compactNumberFieldSx}
                          onChange={(e) =>
                            updateSpec(index, { points: parseInt(e.target.value) || undefined })
                          }
                        />
                      </TableCell>
                      <TableCell sx={{ px: 1 }}>
                        <DenseFilledTextField
                          value={spec.promotion_cash_percent ?? ""}
                          placeholder={t("promotion.percentInherit")}
                          type="number"
                          inputProps={{ min: 0, max: 100 }}
                          fullWidth
                          sx={compactNumberFieldSx}
                          onChange={(e) =>
                            updateSpec(index, {
                              promotion_cash_percent: e.target.value === "" ? undefined : Number(e.target.value),
                            })
                          }
                        />
                      </TableCell>
                      <TableCell sx={{ px: 1 }}>
                        <DenseFilledTextField
                          value={spec.promotion_days_percent ?? ""}
                          placeholder={t("promotion.percentInherit")}
                          type="number"
                          inputProps={{ min: 0, max: 100 }}
                          fullWidth
                          sx={compactNumberFieldSx}
                          onChange={(e) =>
                            updateSpec(index, {
                              promotion_days_percent: e.target.value === "" ? undefined : Number(e.target.value),
                            })
                          }
                        />
                      </TableCell>
                      <TableCell sx={{ px: 0.5, textAlign: "center" }}>
                        <IconButton size="small" onClick={() => removeSpec(index)}>
                          <Delete fontSize="small" />
                        </IconButton>
                      </TableCell>
                    </TableRow>
                  );
                })}
                {specs.length === 0 && (
                  <TableRow>
                    <TableCell colSpan={9} align="center" sx={{ px: 1 }}>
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
