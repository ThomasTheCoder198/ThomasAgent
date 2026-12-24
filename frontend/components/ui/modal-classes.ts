/** The look Dialog and AlertDialog share; the Sheet shares the backdrop. */
export const MODAL_OVERLAY_CLASS =
  "os-backdrop data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:animate-in data-[state=open]:fade-in-0 fixed inset-0 z-40 duration-200";

/** A centred window that zooms in; its size stops short of the viewport edges. */
export const MODAL_CONTENT_CLASS =
  "data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-95 data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95 fixed top-1/2 left-1/2 z-50 max-h-(--layer-max-height) w-(--layer-fit-width) max-w-md -translate-x-1/2 -translate-y-1/2 duration-200";
