import test from "node:test";
import assert from "node:assert/strict";
import fs from "fs-extra";
import os from "os";
import path from "path";
import { execSync } from "child_process";

import {
  ORCHESTRATION_MODE,
  normalizeLanePath,
  pathsOverlap,
  extractLaneMetadata,
  parsePlanLanes,
  analyzeLaneOverlaps,
  initProject,
  createPlan,
  graduatePlanToBeads,
  runBeadsAction,
  isBeadsAvailable,
} from "../src/core.js";

function makeTempDir(prefix = "fw-lanes-") {
  return fs.mkdtempSync(path.join(os.tmpdir(), prefix));
}

test("normalizeLanePath and pathsOverlap enforce exact path/glob boundary rules", () => {
  assert.equal(normalizeLanePath("./src\\core//"), "src/core");
  assert.equal(normalizeLanePath("`web/`"), "web");
  assert.equal(normalizeLanePath("./"), ".");
  assert.equal(normalizeLanePath(""), "");

  // Exact & directory boundary containment
  assert.equal(pathsOverlap("src/core", "src/core/audit.js"), true);
  assert.equal(pathsOverlap("src/core/audit.js", "src/core"), true);
  assert.equal(pathsOverlap("src/core", "src/core-extra/audit.js"), false);
  assert.equal(pathsOverlap("web/", "api/"), false);

  // Globs & wildcards
  assert.equal(pathsOverlap("src/core/**", "src/core/lanes.js"), true);
  assert.equal(pathsOverlap("src/*.js", "src/mcp.js"), true);
  assert.equal(pathsOverlap("src/*.js", "src/mcp.ts"), false);
  assert.equal(pathsOverlap("src/*.js", "src/core/audit.js"), false);
  assert.equal(pathsOverlap(".", "docs/README.md"), true);
});

test("extractLaneMetadata, parsePlanLanes, and analyzeLaneOverlaps classify disjoint vs overlapping work", () => {
  const meta = extractLaneMetadata("From plan _PLANS/SPLIT.md\nLane: frontend\nPaths: `web/`, `public/styles.css`");
  assert.equal(meta.lane, "frontend");
  assert.deepEqual(meta.paths, ["web", "public/styles.css"]);

  const md = `# Multi-Area Feature

## Work Lanes

### Lane: frontend
- **Paths:** \`web/\`, \`styles/\`
1. Build UI controls
2. Add client tests

### Lane: api
- **Paths:** \`api/\`, \`db/\`
1. Add endpoints
`;
  const parsed = parsePlanLanes(md);
  assert.equal(parsed.length, 2);
  assert.equal(parsed[0].name, "frontend");
  assert.deepEqual(parsed[0].paths, ["web", "styles"]);
  assert.deepEqual(parsed[0].steps, ["Build UI controls", "Add client tests"]);

  const disjoint = analyzeLaneOverlaps(parsed);
  assert.equal(disjoint.mode, ORCHESTRATION_MODE.PARALLEL_LANES);
  assert.equal(disjoint.parallelSafeCount, 2);
  assert.equal(disjoint.overlaps.length, 0);

  const overlapping = analyzeLaneOverlaps([
    { id: "ui", title: "UI", lane: "ui", paths: ["src/core"] },
    { id: "be", title: "Core", lane: "be", paths: ["src/core/markdown.js"] },
  ]);
  assert.equal(overlapping.mode, ORCHESTRATION_MODE.SINGLE_THREAD);
  assert.equal(overlapping.overlaps.length, 1);
  assert.match(overlapping.recommendation, /overlap/i);

  const unscoped = analyzeLaneOverlaps([
    { id: "t1", title: "Fix A", description: "No paths" },
    { id: "t2", title: "Fix B", description: "Also no paths" },
  ]);
  assert.equal(unscoped.mode, ORCHESTRATION_MODE.SINGLE_THREAD);
  assert.equal(unscoped.unscoped.length, 2);
});

test("createPlan with lanes and graduatePlanToBeads wire lane metadata and intra-lane dependencies", () => {
  const dir = makeTempDir();
  execSync("git init -q", { cwd: dir });
  initProject(dir, { projectName: "lanes-demo" });

  const plan = createPlan(dir, {
    title: "Parallel Dashboard & API",
    summary: "Split cleanly into disjoint lanes",
    lanes: [
      { name: "web", paths: ["web/", "styles/"], steps: ["Create components", "Wire views"] },
      { name: "api", paths: ["api/"], steps: ["Add route", "Add handler tests"] },
    ],
  });
  assert.equal(plan.laneAnalysis.mode, ORCHESTRATION_MODE.PARALLEL_LANES);
  assert.equal(plan.laneAnalysis.parallelSafeCount, 2);

  const planMd = fs.readFileSync(path.join(dir, plan.path), "utf8");
  assert.match(planMd, /## Work Lanes/);
  assert.match(planMd, /### Lane: web/);

  if (isBeadsAvailable()) {
    const grad = graduatePlanToBeads(dir, plan.slug);
    assert.equal(grad.graduated, true);
    assert.equal(grad.tasks.length, 4);
    assert.equal(grad.laneAnalysis.mode, ORCHESTRATION_MODE.PARALLEL_LANES);

    // Sequential intra-lane dependency means only the 1st task of each of the 2 lanes is ready initially
    const readyRes = runBeadsAction(dir, { action: "ready" });
    const readyTasks = readyRes.ready.filter((i) => i.issue_type !== "epic");
    assert.equal(readyTasks.length, 2);
    assert.equal(readyRes.lanes.mode, ORCHESTRATION_MODE.PARALLEL_LANES);
    assert.equal(readyRes.lanes.parallelSafeCount, 2);
    assert.equal(readyRes.lanes.unscoped.length, 0);
  }

  fs.removeSync(dir);
});
