import { describe, expect, it, vi } from "vitest";
import {
  themeSongCanFind,
  themeSongFollower,
  themeSongWords,
  type ThemeSong,
} from "./theme-song.ts";

const base: ThemeSong = {
  state: "",
  on: true,
  can: true,
  candidates: [],
  links: [],
};

describe("theme song row", () => {
  it("offers Find only while the kind is on, the folder is its own and no theme is there", () => {
    expect(themeSongCanFind(base)).toBe(true);
    expect(themeSongCanFind({ ...base, state: "none" })).toBe(true);
    expect(themeSongCanFind({ ...base, on: false })).toBe(false);
    expect(themeSongCanFind({ ...base, can: false, reason: "look_only" })).toBe(
      false,
    );
    expect(themeSongCanFind({ ...base, state: "present" })).toBe(false);
    expect(themeSongCanFind({ ...base, state: "saved" })).toBe(false);
  });

  it("says why a title gets no theme before what the look found", () => {
    expect(
      themeSongWords({ ...base, can: false, reason: "shared", state: "none" }),
    ).toBe(themeSongWords({ ...base, can: false, reason: "shared" }));
    expect(
      themeSongWords({ ...base, can: false, reason: "look_only" }),
    ).not.toBe(themeSongWords({ ...base, can: false, reason: "shared" }));
    expect(themeSongWords({ ...base, on: false })).not.toBe(
      themeSongWords(base),
    );
    expect(themeSongWords({ ...base, state: "present", on: false })).toBe(
      themeSongWords({ ...base, state: "present" }),
    );
  });
});

describe("theme song follower", () => {
  const flush = async () => {
    for (let i = 0; i < 5; i++) await Promise.resolve();
  };

  it("asks a bounded number of times while queued, and stops when the kind goes off", async () => {
    vi.useFakeTimers();
    try {
      let asked = 0;
      const f = themeSongFollower(
        async () => {
          asked++;
          return { ...base, state: "queued" };
        },
        () => {},
        10,
        3,
      );
      await f.show(1);
      for (let i = 0; i < 10; i++) {
        await vi.advanceTimersByTimeAsync(10);
        await flush();
      }
      expect(asked).toBe(4); // The first read, then at most 3 more.
      expect(f.pending()).toBe(false);

      asked = 0;
      const off = themeSongFollower(
        async () => {
          asked++;
          return { ...base, state: "queued", on: asked === 1 };
        },
        () => {},
        10,
        50,
      );
      await off.show(1);
      for (let i = 0; i < 10; i++) await vi.advanceTimersByTimeAsync(10);
      expect(asked).toBe(2);
      expect(off.pending()).toBe(false);
    } finally {
      vi.useRealTimers();
    }
  });

  it("drops answers and timers of a title no longer shown, and stops on unmount", async () => {
    vi.useFakeTimers();
    try {
      const seen: (number | null)[] = [];
      let release: ((s: ThemeSong) => void) | undefined;
      let asked = 0;
      const f = themeSongFollower(
        (id) => {
          asked++;
          if (id === 1) return new Promise<ThemeSong>((r) => (release = r));
          return Promise.resolve({
            ...base,
            state: "queued",
            candidates: [
              {
                id: `c${id}`,
                provider: "televisiontunes",
                title: "Sample Show",
                track: "Main Theme",
                page: "https://televisiontunes.com/Sample_Show.html",
              },
            ],
          });
        },
        (s) => seen.push(s ? Number(s.candidates[0]?.id.slice(1) ?? 0) : null),
        10,
      );
      const first = f.show(1);
      await f.show(2);
      release?.({
        ...base,
        candidates: [
          {
            id: "c1",
            provider: "televisiontunes",
            title: "Sample Movie",
            track: "Main Theme",
            page: "https://televisiontunes.com/Sample_Movie.html",
          },
        ],
      });
      await first;
      expect(seen).not.toContain(1);
      expect(f.pending()).toBe(true);

      // A change answered after the title moved on is dropped too.
      const late = f.act(
        async () => {
          f.stop();
          return { ...base, state: "choose" };
        },
        () => true,
      );
      expect(await late).toBe(false);
      expect(f.pending()).toBe(false);

      const before = asked;
      await vi.advanceTimersByTimeAsync(100);
      expect(asked).toBe(before);
    } finally {
      vi.useRealTimers();
    }
  });
});
