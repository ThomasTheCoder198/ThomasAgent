import "./styles.css";
import { bootFrame } from "./ui/boot";

export { renderMarkdown } from "./markdown";
export { createChatClient } from "./client/chat-client";
export { WidgetApi } from "./client/api";
export { createSession, readFrameMeta } from "./client/session";
export { mountApp } from "./ui/app";

void bootFrame();
