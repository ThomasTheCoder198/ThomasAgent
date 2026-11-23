"use client";

import { useCallback } from "react";

import { GOOGLE_API_SCRIPT, PICKER_MIME_TYPES, type GooglePickerConfig } from "./contract";

/**
 * The slice of Google's Picker API this app uses (loaded at run time from `apis.google.com`; there is no npm
 * package with its types). The Picker is Google's own iframe: only its trigger and fallbacks are ours.
 */
type PickerDoc = { id: string; name?: string; mimeType?: string };
type PickerResult = { action: string; docs?: PickerDoc[] };
type PickerBuilder = {
  addView(view: unknown): PickerBuilder;
  setOAuthToken(token: string): PickerBuilder;
  setDeveloperKey(key: string): PickerBuilder;
  setAppId(appId: string): PickerBuilder;
  setLocale(locale: string): PickerBuilder;
  setCallback(callback: (result: PickerResult) => void): PickerBuilder;
  build(): { setVisible(visible: boolean): void };
};
export type PickerApi = {
  PickerBuilder: new () => PickerBuilder;
  DocsView: new (viewId?: string) => { setMimeTypes(types: string): unknown };
  ViewId: { DOCS: string };
  Action: { PICKED: string; CANCEL: string };
};
type GoogleGlobal = { picker?: PickerApi };
type GapiGlobal = { load(name: string, callback: () => void): void };

declare global {
  interface Window {
    google?: GoogleGlobal;
    gapi?: GapiGlobal;
  }
}

const PICKER_MODULE = "picker";
let loading: Promise<PickerApi> | undefined;

function loadScript(src: string): Promise<void> {
  return new Promise((resolve, reject) => {
    const script = document.createElement("script");
    script.src = src;
    script.async = true;
    script.onload = () => resolve();
    script.onerror = () => reject(new Error("google api script failed"));
    document.head.append(script);
  });
}

/** Loads `api.js` once per page, then the Picker module; a Picker already on the page is used as it is. */
export function loadPicker(): Promise<PickerApi> {
  const present = window.google?.picker;
  if (present) return Promise.resolve(present);
  loading ??= loadScript(GOOGLE_API_SCRIPT)
    .then(
      () =>
        new Promise<PickerApi>((resolve, reject) => {
          if (!window.gapi) return reject(new Error("gapi missing"));
          window.gapi.load(PICKER_MODULE, () => {
            const picker = window.google?.picker;
            if (picker) resolve(picker);
            else reject(new Error("picker missing"));
          });
        }),
    )
    .catch((error: unknown) => {
      // A failed load is retried by the next click.
      loading = undefined;
      throw error;
    });
  return loading;
}

/** Opens the Picker on Docs and Sheets, single select; resolves the picked Drive file id, or undefined when closed. */
export function openPicker(
  picker: PickerApi,
  config: GooglePickerConfig,
  locale: string,
): Promise<string | undefined> {
  return new Promise((resolve) => {
    const view = new picker.DocsView(picker.ViewId.DOCS);
    view.setMimeTypes(PICKER_MIME_TYPES.join(","));
    new picker.PickerBuilder()
      .addView(view)
      .setOAuthToken(config.accessToken)
      .setDeveloperKey(config.apiKey)
      .setAppId(config.appId)
      .setLocale(locale)
      .setCallback((result) => {
        if (result.action === picker.Action.PICKED) resolve(result.docs?.[0]?.id);
        else if (result.action === picker.Action.CANCEL) resolve(undefined);
      })
      .build()
      .setVisible(true);
  });
}

/** `pick(config)`: load the Picker (once) and let the user choose one Doc or Sheet. */
export function useGooglePicker(locale: string) {
  const pick = useCallback(
    async (config: GooglePickerConfig) => openPicker(await loadPicker(), config, locale),
    [locale],
  );
  return { pick };
}
