import { expect, test } from "bun:test";
import { bytes } from "./bytes";

test("bytes picks a binary unit", () => {
  expect(bytes(undefined)).toBe("—");
  expect(bytes(0)).toBe("0 B");
  expect(bytes(1023)).toBe("1023 B");
  expect(bytes(1536)).toBe("1.5 KiB");
  expect(bytes(12 * 1024 * 1024)).toBe("12 MiB");
  expect(bytes(3 * 1024 ** 4)).toBe("3.0 TiB");
});
