// Webview bridge helpers, extracted from index.html so the app can serve
// a strict Content-Security-Policy without inline scripts.
import type { WebviewAPI } from "./types/webview";

type MenuItem = Parameters<Window["menu"]>[0][number];

// Add selectFiles method if available
if (typeof window.selectFiles === "function") {
  const webview = (window.webview ??= {} as WebviewAPI);

  // Single file selection (returns first file or null)
  webview.selectFile = function () {
    return new Promise((resolve) => {
      window.__selectFilesCallback = (data) => {
        window.__selectFilesCallback = null;
        // For single file, return first file or null
        resolve(data && data.length > 0 ? data[0] : null);
      };
      window.selectFiles?.();
    });
  };

  // Multiple file selection (returns array or null)
  webview.selectMultipleFiles = function () {
    return new Promise((resolve) => {
      window.__selectFilesCallback = (data) => {
        window.__selectFilesCallback = null;
        resolve(data); // Returns array of files or null if cancelled
      };
      window.selectFiles?.();
    });
  };
}

// Add directory selection methods if available
if (typeof window.selectModelsDirectory === "function") {
  const webview = (window.webview ??= {} as WebviewAPI);
  webview.selectModelsDirectory = function () {
    return new Promise((resolve) => {
      window.__selectModelsDirectoryCallback = (path) => {
        window.__selectModelsDirectoryCallback = null;
        resolve(path); // Returns directory path or null if cancelled
      };
      window.selectModelsDirectory?.();
    });
  };
}

if (typeof window.selectWorkingDirectory === "function") {
  const webview = (window.webview ??= {} as WebviewAPI);
  webview.selectWorkingDirectory = function () {
    return new Promise((resolve) => {
      window.__selectWorkingDirectoryCallback = (path) => {
        window.__selectWorkingDirectoryCallback = null;
        resolve(path); // Returns directory path or null if cancelled
      };
      window.selectWorkingDirectory?.();
    });
  };
}

// GGUF conversion input pickers (directory or existing .gguf file)
if (typeof window.selectConvertDirectory === "function") {
  const webview = (window.webview ??= {} as WebviewAPI);
  webview.selectConvertDirectory = function () {
    return new Promise((resolve) => {
      window.__selectConvertDirectoryCallback = (path) => {
        window.__selectConvertDirectoryCallback = null;
        resolve(path);
      };
      window.selectConvertDirectory?.();
    });
  };
}

if (typeof window.selectConvertGGUF === "function") {
  const webview = (window.webview ??= {} as WebviewAPI);
  webview.selectConvertGGUF = function () {
    return new Promise((resolve) => {
      window.__selectConvertGGUFCallback = (path) => {
        window.__selectConvertGGUFCallback = null;
        resolve(path);
      };
      window.selectConvertGGUF?.();
    });
  };
}

if (typeof window.ready === "function") {
  const callReady = () => setTimeout(() => window.ready?.(), 100);
  if (document.readyState === "complete") {
    callReady();
  } else {
    window.addEventListener("load", callReady);
  }
}

if (typeof window.resize === "function") {
  window.addEventListener("resize", function () {
    window.resize?.(window.innerWidth, window.innerHeight);
  });
}

document.addEventListener("keydown", function (e) {
  const target = e.target as HTMLElement | null;
  const isEditable =
    target?.matches("input, textarea, [contenteditable], select") ?? false;

  if (e.key === "Backspace" && !isEditable) {
    e.preventDefault();
  }

  // Only prevent navigation shortcuts when not in editable fields
  if (!isEditable) {
    // Prevent Cmd/Ctrl + Left/Right arrow navigation
    if (
      (e.ctrlKey || e.metaKey) &&
      (e.key === "ArrowLeft" || e.key === "ArrowRight")
    ) {
      e.preventDefault();
      return false;
    }

    // Prevent Alt + Left/Right arrow navigation (Windows/Linux)
    if (e.altKey && (e.key === "ArrowLeft" || e.key === "ArrowRight")) {
      e.preventDefault();
      return false;
    }
  }

  // Always prevent F5 refresh
  if (e.key === "F5") {
    e.preventDefault();
    return false;
  }

  // Always prevent Ctrl/Cmd + Shift + R (hard refresh)
  if ((e.ctrlKey || e.metaKey) && e.shiftKey && e.key === "r") {
    e.preventDefault();
    return false;
  }
});

// Prevent mouse button navigation (back/forward buttons)
document.addEventListener("mousedown", function (e) {
  // Mouse button 3 is back, button 4 is forward
  if (e.button === 3 || e.button === 4) {
    e.preventDefault();
    return false;
  }
});

// Prevent drag and drop navigation
document.addEventListener("dragover", function (e) {
  e.preventDefault();
  return false;
});

document.addEventListener("drop", function (e) {
  e.preventDefault();
  return false;
});

// TODO (jmorganca): this is a way for different components to elect
// to show custom context menu items on top of the default one
// we should integrate this better since it's confusing to follow
document.addEventListener(
  "contextmenu",
  function (e) {
    window.setContextMenuItems?.([]);
    let target: EventTarget | null = e.target;
    while (target && target !== document) {
      if (
        target instanceof Element &&
        target.classList.contains("allow-context-menu")
      ) {
        return true;
      }
      target = target instanceof Node ? target.parentElement : null;
    }
    e.preventDefault();
    return false;
  },
  true,
);

let menuPromiseResolve: ((value: string | null) => void) | null = null;

window.menu = function (items: MenuItem[]) {
  return new Promise((resolve) => {
    menuPromiseResolve = resolve;
    window.setContextMenuItems?.(items);
  });
};

window.handleContextMenuResult = function (selected) {
  if (menuPromiseResolve) {
    menuPromiseResolve(selected);
    menuPromiseResolve = null;
  }
};
