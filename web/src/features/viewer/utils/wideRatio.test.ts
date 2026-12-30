import { describe, expect, it } from "vitest";
import { WIDE_RATIO_THRESHOLD } from "./constants";

describe("WIDE_RATIO_THRESHOLD", () => {
  const isWide = (width: number, height: number) => width > 0 && height > 0 && width > height * WIDE_RATIO_THRESHOLD;

  it("detects standard 2-page book scans (1.25~1.35 ratio) as wide", () => {
    expect(isWide(986, 769)).toBe(true);   // ratio 1.282
    expect(isWide(2928, 2225)).toBe(true); // ratio 1.316
  });

  it("does not misclassify single portrait or square pages as wide", () => {
    expect(isWide(1000, 1400)).toBe(false); // ratio 0.714
    expect(isWide(1000, 1000)).toBe(false); // ratio 1.000
  });
});
