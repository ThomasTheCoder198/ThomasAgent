"use client";

import { createContext } from "react";

/**
 * True while the thread shows a conversation the viewer did not start. Core refuses every write to it, so the
 * run line draws approval signs as a record only (no answer buttons).
 */
export const ChatReadOnlyContext = createContext(false);
