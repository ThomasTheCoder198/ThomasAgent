// Entry of the operator-console preview bundle (ES module, built by `task widget:build` into the frontend's public
// folder). It is not part of the visitor frame and has no size budget; the console loads it at runtime, so the
// frontend build never imports across package roots.
import css from "../frame/styles.css";
import type { App, AppDeps } from "../frame/ui/app";
import { mountPreview } from "./mount";

export { responseError } from "../frame/client/api";
export { createChatClient } from "../frame/client/chat-client";
export { BUBBLE_STYLE, CHAT_LABEL, FRAME_STYLE } from "../loader";
export type { ChatApi, ChatClient, ChatMessage, ChatState } from "../frame/client/chat-client";
export type { AppDeps, FrameServices, PreviewData } from "../frame/ui/app";

export function mount(host: HTMLElement, deps: AppDeps, dark: boolean): App {
  return mountPreview(host, css as unknown as string, deps, dark);
}
