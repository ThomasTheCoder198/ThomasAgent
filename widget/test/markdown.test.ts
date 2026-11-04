import { expect, it } from "vitest";
import { renderMarkdown } from "../src/frame/markdown";

it("renders markdown with a sanitizer in the production dependency path", () => {
  const container = document.createElement("div");
  container.innerHTML = renderMarkdown(
    "**Hello** <img src=x onerror=alert(1)> [bad](javascript:alert(1))",
  );
  expect(container.querySelector("strong")?.textContent).toBe("Hello");
  expect(container.querySelector("[onerror]")).toBeNull();
  expect(container.querySelector('a[href^="javascript:"]')).toBeNull();
});

it.each([
  "<script>alert(1)</script>",
  "<svg onload=alert(1)></svg>",
  "[bad](data:text/html,attack)",
  "[bad](vbscript:attack)",
])("escapes raw HTML and rejects dangerous protocols: %s", (input) => {
  const container = document.createElement("div");
  container.innerHTML = renderMarkdown(input);
  expect(container.querySelector("script,svg,[onload]")).toBeNull();
  expect(container.querySelector('a[href^="data:"],a[href^="vbscript:"]')).toBeNull();
});
