import { createSlice, PayloadAction } from "@reduxjs/toolkit";

export interface FileAuditState {
  // Violation notice dialog: shown when a blocked action returns
  // CodeFileViolated (40090).
  violationOpen: boolean;
  violationReason: string;
  // Hashid of the blocked file when the error carries a structured detail;
  // enables the direct appeal entry inside the notice dialog.
  violationFileID?: string;
  // Appeal dialog: opened from the context menu or the notice dialog.
  appealOpen: boolean;
  appealFileID?: string;
  appealFileName?: string;
  appealIntroHTML: string;
  // The admin-maintained reason library for the appeal quick-pick chips.
  appealReasons: string[];
  appealImageMax: number;
  appealImageMaxSize: number;
  // "My appeals" list dialog: appeal history and review progress.
  myAppealsOpen: boolean;
}

const initialState: FileAuditState = {
  violationOpen: false,
  violationReason: "",
  violationFileID: undefined,
  appealOpen: false,
  appealIntroHTML: "",
  appealReasons: [],
  appealImageMax: 3,
  appealImageMaxSize: 2097152,
  myAppealsOpen: false,
};

export const fileAuditSlice = createSlice({
  name: "fileAudit",
  initialState,
  reducers: {
    showViolationDialog: (state, action: PayloadAction<{ reason?: string; fileID?: string }>) => {
      state.violationOpen = true;
      state.violationReason = action.payload.reason ?? "";
      state.violationFileID = action.payload.fileID;
    },
    closeViolationDialog: (state) => {
      state.violationOpen = false;
      state.violationFileID = undefined;
    },
    openAppealDialog: (
      state,
      action: PayloadAction<{
        fileID: string;
        fileName?: string;
        introHTML?: string;
        reasons?: string[];
        imageMax?: number;
        imageMaxSize?: number;
      }>,
    ) => {
      state.appealOpen = true;
      state.appealFileID = action.payload.fileID;
      state.appealFileName = action.payload.fileName;
      state.appealIntroHTML = action.payload.introHTML ?? "";
      if (action.payload.reasons !== undefined) {
        state.appealReasons = action.payload.reasons;
      }
      if (action.payload.imageMax !== undefined) {
        state.appealImageMax = action.payload.imageMax;
      }
      if (action.payload.imageMaxSize !== undefined) {
        state.appealImageMaxSize = action.payload.imageMaxSize;
      }
    },
    closeAppealDialog: (state) => {
      state.appealOpen = false;
    },
    showMyAppealsDialog: (state) => {
      state.myAppealsOpen = true;
    },
    closeMyAppealsDialog: (state) => {
      state.myAppealsOpen = false;
    },
  },
});

export const {
  showViolationDialog,
  closeViolationDialog,
  openAppealDialog,
  closeAppealDialog,
  showMyAppealsDialog,
  closeMyAppealsDialog,
} = fileAuditSlice.actions;

export default fileAuditSlice.reducer;
