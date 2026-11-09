import type { Locale } from "./client/api";

const DEFAULT_LOCALE: Locale = "vi";

/** Config locale wins; the browser language only decides when the config has none. */
export function pickLocale(configured: string | undefined, browser: string | undefined): Locale {
  if (configured === "vi" || configured === "en") return configured;
  return browser?.toLowerCase().startsWith("en") ? "en" : DEFAULT_LOCALE;
}

export interface Strings {
  placeholder: string;
  send: string;
  stop: string;
  close: string;
  menu: string;
  newChat: string;
  erase: string;
  eraseTitle: string;
  eraseBody: string;
  eraseConfirm: string;
  keep: string;
  name: string;
  email: string;
  identityIntro: string;
  continue: string;
  skip: string;
  nameRequired: string;
  emailInvalid: string;
  viewDocument: string;
  loadingDocument: string;
  closeSheet: string;
  page: string;
  repeats: string;
  source: string;
  interrupted: string;
  flagged: string;
}

const STRINGS: Record<Locale, Strings> = {
  vi: {
    placeholder: "Nhập câu hỏi…",
    send: "Gửi",
    stop: "Dừng",
    close: "Đóng",
    menu: "Menu",
    newChat: "Cuộc trò chuyện mới",
    erase: "Xoá cuộc trò chuyện của tôi",
    eraseTitle: "Xoá cuộc trò chuyện của tôi?",
    eraseBody: "Mọi tin nhắn của bạn trong widget này sẽ bị xoá và không thể khôi phục.",
    eraseConfirm: "Xoá",
    keep: "Giữ lại",
    name: "Tên",
    email: "Email",
    identityIntro: "Để lưu lịch sử trò chuyện, hãy cho biết tên và email của bạn.",
    continue: "Tiếp tục",
    skip: "Bỏ qua",
    nameRequired: "Vui lòng nhập tên.",
    emailInvalid: "Email chưa hợp lệ.",
    viewDocument: "Xem tài liệu",
    loadingDocument: "Đang tải tài liệu…",
    closeSheet: "Đóng",
    page: "trang",
    repeats: "trích dẫn",
    source: "Nguồn",
    interrupted: "Câu trả lời bị gián đoạn.",
    flagged: "Có thể không khớp nguồn",
  },
  en: {
    placeholder: "Type a question…",
    send: "Send",
    stop: "Stop",
    close: "Close",
    menu: "Menu",
    newChat: "New conversation",
    erase: "Delete my conversations",
    eraseTitle: "Delete my conversations?",
    eraseBody: "All your messages in this widget will be deleted and cannot be restored.",
    eraseConfirm: "Delete",
    keep: "Keep",
    name: "Name",
    email: "Email",
    identityIntro: "To keep your chat history, tell us your name and email.",
    continue: "Continue",
    skip: "Skip",
    nameRequired: "Please enter your name.",
    emailInvalid: "That email looks invalid.",
    viewDocument: "View document",
    loadingDocument: "Loading document…",
    closeSheet: "Close",
    page: "page",
    repeats: "citations",
    source: "Source",
    interrupted: "The reply was interrupted.",
    flagged: "May not match the source",
  },
};

export const strings = (locale: Locale): Strings => STRINGS[locale];
