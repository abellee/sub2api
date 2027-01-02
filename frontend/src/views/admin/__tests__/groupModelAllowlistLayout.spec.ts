import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, resolve } from "node:path";

import { describe, expect, it } from "vitest";

const currentDir = dirname(fileURLToPath(import.meta.url));
const groupsViewSource = readFileSync(
  resolve(currentDir, "../GroupsView.vue"),
  "utf8",
);

describe("groups model allowlist layout", () => {
  it("keeps the toolbar outside of the scrolling list content", () => {
    const editor = readFileSync(resolve(currentDir, "../GroupModelAllowlistEditor.vue"), "utf8");
    expect(groupsViewSource.match(/<GroupModelAllowlistEditor/g)).toHaveLength(2);
    expect(editor).toContain("overflow-hidden rounded-lg border");
    expect(editor).toContain("overflow-y-auto");
    expect(editor.indexOf('selectAllModelAllowlistItems(state)')).toBeLessThan(editor.indexOf('overflow-y-auto'));
    expect(editor).not.toContain("sticky top-0");
  });

  it("uses a wide dialog and keeps model pricing controls responsive", () => {
    expect(groupsViewSource).toContain('width="wide"');
    expect(groupsViewSource).toContain(
      "btn btn-secondary shrink-0 whitespace-nowrap",
    );
  });
});
