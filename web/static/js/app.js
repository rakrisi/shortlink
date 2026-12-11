(function () {
  "use strict";

  var csrfMeta = document.querySelector('meta[name="csrf-token"]');
  var csrfToken = csrfMeta ? csrfMeta.getAttribute("content") : "";

  // Attach the CSRF token to every HTMX request. JSON API clients use Bearer tokens.
  document.body.addEventListener("htmx:configRequest", function (event) {
    if (csrfToken) {
      event.detail.headers["X-CSRF-Token"] = csrfToken;
    }
  });

  // Form validation responses are rendered fragments, so allow 422 swaps.
  document.body.addEventListener("htmx:beforeSwap", function (event) {
    if (event.detail.xhr.status === 422) {
      event.detail.shouldSwap = true;
      event.detail.isError = false;
    }
  });

  function removeToast(box) {
    if (!box) return;
    box.classList.add("toast-out");
    window.setTimeout(function () {
      box.remove();
    }, 240);
  }

  function scheduleToast(box) {
    if (!box || box.dataset.timer) return;
    box.dataset.timer = "1";
    window.setTimeout(function () {
      removeToast(box);
    }, 6000);
  }

  function initToasts() {
    var nodes = document.querySelectorAll("[data-toast]");
    for (var i = 0; i < nodes.length; i += 1) {
      scheduleToast(nodes[i]);
    }
  }

  function showToast(message, kind) {
    var host = document.getElementById("toasts");
    if (!host) return;

    var box = document.createElement("div");
    box.className = "toast toast-" + (kind || "info");
    box.setAttribute("data-toast", "");
    box.setAttribute("role", "status");

    var text = document.createElement("span");
    text.className = "toast-text";
    text.textContent = message;

    var close = document.createElement("button");
    close.type = "button";
    close.className = "toast-close";
    close.setAttribute("data-dismiss-toast", "");
    close.setAttribute("aria-label", "Dismiss");
    close.textContent = "\u00d7";

    box.appendChild(text);
    box.appendChild(close);
    host.appendChild(box);
    scheduleToast(box);
  }

  function copyText(value) {
    if (navigator.clipboard && window.isSecureContext) {
      return navigator.clipboard.writeText(value);
    }
    return new Promise(function (resolve, reject) {
      var input = document.createElement("textarea");
      input.value = value;
      input.setAttribute("readonly", "");
      input.className = "sr-only";
      document.body.appendChild(input);
      input.select();
      try {
        var ok = document.execCommand("copy");
        input.remove();
        ok ? resolve() : reject(new Error("copy failed"));
      } catch (err) {
        input.remove();
        reject(err);
      }
    });
  }

  document.addEventListener("click", function (event) {
    var dismiss = event.target.closest("[data-dismiss-toast]");
    if (dismiss) {
      removeToast(dismiss.closest("[data-toast]"));
      return;
    }

    var flashClose = event.target.closest("[data-dismiss-flash]");
    if (flashClose) {
      var banner = flashClose.closest("[data-flash]");
      if (banner) banner.remove();
      return;
    }

    var button = event.target.closest("[data-copy]");
    if (!button) return;

    var value = button.getAttribute("data-copy") || "";
    copyText(value)
      .then(function () {
        showToast("Copied " + value, "success");
      })
      .catch(function () {
        showToast("Could not copy to the clipboard.", "error");
      });
  });

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", initToasts);
  } else {
    initToasts();
  }
  document.body.addEventListener("htmx:afterSwap", initToasts);

  document.body.addEventListener("shortlink:toast", function (event) {
    var detail = event.detail || {};
    showToast(detail.message || "Done.", detail.kind || "success");
  });
})();
