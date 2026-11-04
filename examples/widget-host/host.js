const DEFAULT_WIDGET_ORIGIN = "http://localhost:8085";
const KEY_PATTERN = /^wk_[A-Za-z0-9_-]+$/;
const params = new URLSearchParams(location.search);
const key = params.get("key");
if (key && KEY_PATTERN.test(key)) {
  const origin = new URL(params.get("widgetOrigin") || DEFAULT_WIDGET_ORIGIN);
  if (origin.protocol === "http:" || origin.protocol === "https:") {
    const script = document.createElement("script");
    script.async = true;
    script.src = new URL("/widget/loader.js", origin.origin).href;
    script.dataset.widgetKey = key;
    document.body.append(script);
    document.getElementById("status").textContent = `Host: ${location.origin}. Open Chat to inspect the widget.`;
  }
}
