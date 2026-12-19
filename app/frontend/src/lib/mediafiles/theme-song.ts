import { t } from "#lib/core/i18n/i18n.svelte.ts";

/** One theme a provider offers for a title. */
export type ThemeCandidate = {
  id: string;
  provider: string;
  title: string;
  track: string;
  year?: number;
  page: string;
};

/** A title's theme song, as GET /titles/{id}/theme-song answers. */
export type ThemeSong = {
  state: "" | "queued" | "saved" | "present" | "choose" | "none" | "failed";
  on: boolean;
  can: boolean;
  reason?: "no_folder" | "look_only" | "shared";
  provider?: string;
  source_url?: string;
  candidates: ThemeCandidate[];
  links: { provider: string; url: string }[];
};

/** The row's tip: why nothing can happen, or what is in the folder. */
export function themeSongWords(s: ThemeSong): string {
  if (s.state === "saved") return t("mediafiles.themeSong.saved");
  if (s.state === "present") return t("mediafiles.themeSong.present");
  if (!s.can) {
    if (s.reason === "look_only") return t("mediafiles.themeSong.lookOnly");
    if (s.reason === "shared") return t("mediafiles.themeSong.shared");
    return t("mediafiles.themeSong.noFolder");
  }
  if (!s.on) return t("mediafiles.themeSong.off");
  switch (s.state) {
    case "queued":
      return t("mediafiles.themeSong.queued");
    case "choose":
      return t("mediafiles.themeSong.choose");
    case "none":
      return t("mediafiles.themeSong.none");
    case "failed":
      return t("mediafiles.themeSong.failed");
  }
  return t("mediafiles.themeSong.missing");
}

/** Find theme song is offered while the kind is on, the title has its own folder and no theme is there. */
export function themeSongCanFind(s: ThemeSong): boolean {
  return s.on && s.can && s.state !== "saved" && s.state !== "present";
}

/** A provider's name as shown. */
export function themeSongProvider(p: string): string {
  if (p === "themerrdb") return t("mediafiles.themeSong.provider.themerrdb");
  if (p === "televisiontunes")
    return t("mediafiles.themeSong.provider.televisiontunes");
  return p;
}

/**
 * Follows one title's theme song while a look or a save runs. Each show()
 * starts a new title and drops every answer and timer of the one before,
 * so nothing from one title lands on the next; stop() ends it for good.
 * It asks again only while the kind is on and waiting says so, at most max
 * times, and never runs two timers at once.
 */
export function themeSongFollower(
  get: (id: number) => Promise<ThemeSong>,
  set: (s: ThemeSong | null) => void,
  delay = 3000,
  max = 40,
) {
  let shown = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let id = 0;

  function follow(
    at: number,
    waiting: (s: ThemeSong) => boolean,
    left: number,
  ) {
    clearTimeout(timer);
    timer = undefined;
    if (at !== shown || left <= 0) return;
    timer = setTimeout(async () => {
      timer = undefined;
      let got: ThemeSong;
      try {
        got = await get(id);
      } catch {
        return; // Stops following; the next visit reads it again.
      }
      if (at !== shown) return;
      set(got);
      if (got.on && waiting(got)) follow(at, waiting, left - 1);
    }, delay);
  }

  return {
    /** Ends the current title: its answers and timers are dropped. */
    stop() {
      shown++;
      clearTimeout(timer);
      timer = undefined;
    },
    /** Shows a title: reads it once, and follows while it is queued. */
    async show(titleId: number) {
      this.stop();
      id = titleId;
      set(null);
      const at = shown;
      let got: ThemeSong | null = null;
      try {
        got = await get(titleId);
      } catch {
        // No row is better than a broken one.
      }
      if (at !== shown) return;
      set(got);
      if (got?.on && got.state === "queued")
        follow(at, (s) => s.state === "queued", max);
    },
    /** Runs a change; its answer counts only while the same title is shown. Gives false when it no longer is. */
    async act(
      run: () => Promise<ThemeSong>,
      waiting: (s: ThemeSong) => boolean,
    ): Promise<boolean> {
      const at = shown;
      const got = await run();
      if (at !== shown) return false;
      set(got);
      if (got.on && waiting(got)) follow(at, waiting, max);
      return true;
    },
    /** The current title's number, for checks after an await. */
    current: () => shown,
    pending: () => timer !== undefined,
  };
}
