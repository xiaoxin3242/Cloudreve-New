import ChevronRight from "../../Icons/ChevronRight.tsx";
import Dismiss from "../../Icons/Dismiss.tsx";
import { Box, Dialog, IconButton, Typography } from "@mui/material";

export interface AppealLightboxImage {
  id: number;
  src: string;
}

/**
 * Lightweight lightbox for appeal evidence photos, shared by the user-side
 * appeal detail dialog and the admin appeal resolve dialog. Renders a
 * frameless overlay showing one image at a time; arrow buttons page through
 * the image list when there is more than one. The parent owns the open
 * state: pass `index: null` to close, a number to open at that image, and
 * update it from `onNavigate` when the user pages through.
 */
const AppealImageLightbox = ({
  images,
  index,
  onNavigate,
  onClose,
}: {
  images: AppealLightboxImage[];
  index: number | null;
  onNavigate: (index: number) => void;
  onClose: () => void;
}) => {
  const open = index != null && images.length > 0;
  const safeIndex = index != null ? Math.min(Math.max(index, 0), images.length - 1) : 0;
  const current = open ? images[safeIndex] : undefined;
  const hasPrev = images.length > 1 && safeIndex > 0;
  const hasNext = images.length > 1 && safeIndex < images.length - 1;

  return (
    <Dialog
      open={open}
      onClose={onClose}
      maxWidth={false}
      onClick={onClose}
      PaperProps={{
        elevation: 0,
        sx: {
          bgcolor: "transparent",
          boxShadow: "none",
          overflow: "visible",
          maxWidth: "none",
          maxHeight: "none",
        },
      }}
      slotProps={{ backdrop: { sx: { bgcolor: "rgba(0, 0, 0, 0.75)" } } }}
    >
      <Box
        sx={{ position: "relative", display: "flex", alignItems: "center", justifyContent: "center" }}
        onClick={(e) => e.stopPropagation()}
      >
        {hasPrev && (
          <IconButton
            aria-label="previous"
            onClick={() => onNavigate(safeIndex - 1)}
            sx={{
              position: "absolute",
              left: { xs: -8, sm: -56 },
              top: "50%",
              transform: "translateY(-50%)",
              color: "#fff",
              bgcolor: "rgba(0, 0, 0, 0.35)",
              "&:hover": { bgcolor: "rgba(0, 0, 0, 0.55)" },
              zIndex: 2,
            }}
          >
            <ChevronRight sx={{ transform: "scaleX(-1)" }} />
          </IconButton>
        )}
        {current && (
          <Box
            component="img"
            src={current.src}
            alt={`#${current.id}`}
            sx={{
              display: "block",
              maxWidth: { xs: "92vw", sm: "86vw" },
              maxHeight: { xs: "78vh", sm: "85vh" },
              objectFit: "contain",
              borderRadius: 1,
            }}
            onClick={onClose}
          />
        )}
        {hasNext && (
          <IconButton
            aria-label="next"
            onClick={() => onNavigate(safeIndex + 1)}
            sx={{
              position: "absolute",
              right: { xs: -8, sm: -56 },
              top: "50%",
              transform: "translateY(-50%)",
              color: "#fff",
              bgcolor: "rgba(0, 0, 0, 0.35)",
              "&:hover": { bgcolor: "rgba(0, 0, 0, 0.55)" },
              zIndex: 2,
            }}
          >
            <ChevronRight />
          </IconButton>
        )}
        <IconButton
          aria-label="close"
          onClick={onClose}
          sx={{
            position: "absolute",
            top: { xs: -44, sm: -48 },
            right: { xs: -4, sm: -48 },
            color: "#fff",
            bgcolor: "rgba(0, 0, 0, 0.35)",
            "&:hover": { bgcolor: "rgba(0, 0, 0, 0.55)" },
          }}
        >
          <Dismiss />
        </IconButton>
        {images.length > 1 && (
          <Typography
            variant="caption"
            sx={{
              position: "absolute",
              bottom: { xs: -28, sm: -30 },
              left: "50%",
              transform: "translateX(-50%)",
              color: "#fff",
              whiteSpace: "nowrap",
              textShadow: "0 1px 3px rgba(0,0,0,0.7)",
            }}
          >
            {safeIndex + 1} / {images.length}
          </Typography>
        )}
      </Box>
    </Dialog>
  );
};

export default AppealImageLightbox;
