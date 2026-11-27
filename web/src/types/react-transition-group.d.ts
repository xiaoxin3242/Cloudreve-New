// Minimal ambient declarations for react-transition-group, whose upstream
// package ships no type definitions. Replace with @types/react-transition-group
// if the real type package is ever installed.
declare module "react-transition-group" {
  import type * as React from "react";

  export interface TransitionProps {
    in?: boolean;
    mountOnEnter?: boolean;
    unmountOnExit?: boolean;
    appear?: boolean;
    enter?: boolean;
    exit?: boolean;
    timeout?: number | { appear?: number; enter?: number; exit?: number };
    addEndListener?: (node: HTMLElement, done: () => void) => void;
    onEnter?: (node: HTMLElement, isAppearing: boolean) => void;
    onEntering?: (node: HTMLElement, isAppearing: boolean) => void;
    onEntered?: (node: HTMLElement, isAppearing: boolean) => void;
    onExit?: (node: HTMLElement) => void;
    onExiting?: (node: HTMLElement) => void;
    onExited?: (node: HTMLElement) => void;
    children?: React.ReactNode;
  }

  export const Transition: React.FC<TransitionProps>;
  export const CSSTransition: React.FC<TransitionProps & { classNames?: string }>;
  export const SwitchTransition: React.FC<{ mode?: "in-out" | "out-in"; children?: React.ReactNode }>;
  export const TransitionGroup: React.FC<{ component?: React.ElementType; children?: React.ReactNode }>;
}
