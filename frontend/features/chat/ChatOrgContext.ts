"use client";

import { createContext } from "react";

/** The conversation's scope, independent of the shell's currently selected org. */
export const ChatOrgContext = createContext<string | null>(null);
