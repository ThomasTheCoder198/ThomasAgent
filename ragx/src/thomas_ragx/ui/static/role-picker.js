// Progressive enhancement of the Roles page: the server renders a working <select name="model_id">;
// this turns it into a WAI-ARIA 1.2 combobox that filters by substring. The select stays in the form
// (hidden) and carries the value, so submit, CSRF and the server-side capability check are unchanged.
// External file: the CSP allows script-src 'self' only.
(function () {
  "use strict";

  var uid = 0;

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) { node.className = className; }
    if (text !== undefined) { node.textContent = text; }
    return node;
  }

  function rowOf(event) {
    return event.target instanceof Element ? event.target.closest(".combo-option") : null;
  }

  function enhance(root) {
    var select = root.querySelector("select");
    if (!select) { return; }
    uid += 1;
    var listId = "combo-list-" + uid;
    var freeLabel = root.getAttribute("data-free") || "";
    var items = Array.prototype.map.call(select.options, function (option, index) {
      return {
        value: option.value,
        name: option.textContent,
        facts: option.getAttribute("data-facts") || "",
        free: option.getAttribute("data-free") === "true",
        search: option.textContent.toLowerCase(),
        id: listId + "-" + index
      };
    });

    var input = el("input", "combo-input");
    // No type attribute: a bare <input> takes the UI's text-field styling and defaults to text.
    input.setAttribute("role", "combobox");
    input.setAttribute("aria-autocomplete", "list");
    input.setAttribute("aria-expanded", "false");
    input.setAttribute("aria-controls", listId);
    input.setAttribute("autocomplete", "off");
    input.setAttribute("autocapitalize", "off");
    input.spellcheck = false;
    // The visible <label for> keeps naming the control: the id moves from the select to the input.
    input.id = select.id;
    select.removeAttribute("id");
    var label = document.querySelector('label[for="' + input.id + '"]');
    var hint = root.querySelector("[data-combo-hint]");
    if (hint) { input.setAttribute("aria-describedby", hint.id); }

    var popup = el("div", "combo-popup");
    popup.hidden = true;
    var list = el("ul", "combo-list");
    list.id = listId;
    list.setAttribute("role", "listbox");
    list.setAttribute("aria-label", label ? label.textContent : "");
    var empty = el("p", "combo-empty", root.getAttribute("data-empty") || "");
    empty.setAttribute("role", "status");
    empty.hidden = true;
    popup.appendChild(list);
    popup.appendChild(empty);

    select.hidden = true;
    select.tabIndex = -1;
    root.classList.add("is-enhanced");
    root.insertBefore(input, select);
    root.appendChild(popup);

    var matches = items;
    var active = -1;
    var open = false;

    function committed() {
      for (var i = 0; i < items.length; i += 1) {
        if (items[i].value === select.value) { return items[i]; }
      }
      return items[0];
    }

    function showCommitted() {
      var item = committed();
      input.value = item.value === "" ? "" : item.name;
      input.placeholder = items[0].name;
    }

    function render() {
      var chosen = select.value;
      var fragment = document.createDocumentFragment();
      matches.forEach(function (item) {
        var row = el("li", "combo-option");
        row.id = item.id;
        row.setAttribute("role", "option");
        row.setAttribute("aria-selected", String(item.value === chosen));
        row.setAttribute("data-value", item.value);
        row.appendChild(el("span", "combo-name" + (item.value === "" ? " is-unassigned" : " tabular"), item.name));
        if (item.facts || item.free) {
          var facts = el("span", "combo-facts");
          if (item.free) { facts.appendChild(el("span", "chip free-tag", freeLabel)); }
          if (item.facts) { facts.appendChild(el("span", "tabular", item.facts)); }
          row.appendChild(facts);
        }
        fragment.appendChild(row);
      });
      list.textContent = "";
      list.appendChild(fragment);
      list.hidden = matches.length === 0;
      empty.hidden = matches.length !== 0;
    }

    function setActive(index, scroll) {
      var rows = list.children;
      if (active >= 0 && rows[active]) { rows[active].classList.remove("is-active"); }
      active = index;
      if (active >= 0 && rows[active]) {
        rows[active].classList.add("is-active");
        input.setAttribute("aria-activedescendant", rows[active].id);
        if (scroll) { rows[active].scrollIntoView({ block: "nearest" }); }
      } else {
        input.removeAttribute("aria-activedescendant");
      }
    }

    function indexOfCommitted() {
      var chosen = committed();
      for (var i = 0; i < matches.length; i += 1) {
        if (matches[i] === chosen) { return i; }
      }
      return matches.length ? 0 : -1;
    }

    function filter(query) {
      var needle = query.trim().toLowerCase();
      // "Not assigned" clears the role: offered while nothing is typed.
      matches = items.filter(function (item) {
        return needle === "" || (item.value !== "" && item.search.indexOf(needle) !== -1);
      });
      render();
      active = -1;
      setActive(needle === "" ? indexOfCommitted() : (matches.length ? 0 : -1), true);
    }

    function openList(query) {
      open = true;
      popup.hidden = false;
      input.setAttribute("aria-expanded", "true");
      filter(query);
    }

    function closeList() {
      open = false;
      popup.hidden = true;
      input.setAttribute("aria-expanded", "false");
      setActive(-1, false);
    }

    function choose(item) {
      if (select.value !== item.value) {
        select.value = item.value;
        select.dispatchEvent(new Event("change", { bubbles: true }));
      }
      closeList();
      showCommitted();
    }

    function move(delta) {
      if (!open) { openList(""); return; }
      if (!matches.length) { return; }
      setActive((active + delta + matches.length) % matches.length, true);
    }

    input.addEventListener("focus", function () { input.select(); });
    input.addEventListener("click", function () {
      if (!open) { openList(""); input.select(); }
    });
    input.addEventListener("input", function () { openList(input.value); });
    input.addEventListener("keydown", function (event) {
      if (event.key === "ArrowDown") {
        event.preventDefault();
        if (event.altKey) { if (!open) { openList(""); } } else { move(1); }
      } else if (event.key === "ArrowUp") {
        event.preventDefault();
        move(-1);
      } else if (event.key === "Enter") {
        // Closed: Enter submits the form as usual. Open: it picks the highlighted row.
        if (open) {
          event.preventDefault();
          if (active >= 0 && matches[active]) { choose(matches[active]); }
        }
      } else if (event.key === "Escape" && open) {
        event.preventDefault();
        closeList();
        showCommitted();
        input.select();
      }
      // Home/End and the rest keep editing the text, as the 1.2 pattern asks of a combobox input.
    });
    input.addEventListener("blur", function () {
      closeList();
      showCommitted();
    });
    // mousedown would blur the input before click lands: keep focus, choose on click.
    popup.addEventListener("mousedown", function (event) { event.preventDefault(); });
    list.addEventListener("click", function (event) {
      var row = rowOf(event);
      if (!row) { return; }
      var value = row.getAttribute("data-value");
      for (var i = 0; i < items.length; i += 1) {
        if (items[i].value === value) { choose(items[i]); return; }
      }
    });
    list.addEventListener("mousemove", function (event) {
      var row = rowOf(event);
      var index = row ? Array.prototype.indexOf.call(list.children, row) : -1;
      if (index >= 0 && index !== active) { setActive(index, false); }
    });
    // Back/forward restores the select's value: show it.
    window.addEventListener("pageshow", showCommitted);

    showCommitted();
  }

  // Save stays disabled until a role differs from what the page loaded (data-initial is the stored
  // assignment). Without this script the button is always enabled and the server ignores unchanged roles.
  function watchDirty(form) {
    var save = form.querySelector("[data-roles-save]");
    var selects = form.querySelectorAll("select[data-initial]");
    if (!save) { return; }
    function refresh() {
      var dirty = Array.prototype.some.call(selects, function (select) {
        return select.value !== select.getAttribute("data-initial");
      });
      save.disabled = !dirty;
    }
    form.addEventListener("change", refresh);
    window.addEventListener("pageshow", refresh);
    refresh();
  }

  document.addEventListener("DOMContentLoaded", function () {
    document.querySelectorAll("[data-combobox]").forEach(enhance);
    document.querySelectorAll("[data-roles-form]").forEach(watchDirty);
  });
})();
