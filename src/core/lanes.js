/* ============================================================================
   Deterministic Work Lanes & Path-Overlap Contracts (Pattern 2)
   ============================================================================ */

export const ORCHESTRATION_MODE = Object.freeze({
  SINGLE_THREAD: "single_thread",
  PARALLEL_LANES: "parallel_lanes",
});

export function normalizeLanePath(rawPath) {
  let clean = String(rawPath || "")
    .trim()
    .replace(/^[`"']+|[`"']+$/g, "")
    .replace(/\\/g, "/")
    .replace(/\/+/g, "/");

  if (!clean) return "";
  if (clean === "." || clean === "./" || clean === "/") return ".";

  while (clean.startsWith("./")) {
    clean = clean.slice(2);
  }
  if (!clean || clean === ".") return ".";
  clean = clean.replace(/\/+$/g, "");
  return clean || ".";
}

function globToRegex(glob) {
  let out = "^";
  for (let i = 0; i < glob.length; i++) {
    const ch = glob[i];
    if (ch === "*") {
      if (glob[i + 1] === "*") {
        if (glob[i + 2] === "/") {
          out += "(?:.*/)?";
          i += 2;
        } else {
          out += ".*";
          i += 1;
        }
      } else {
        out += "[^/]*";
      }
    } else if (/[.+?^${}()|[\]\\]/.test(ch)) {
      out += `\\${ch}`;
    } else {
      out += ch;
    }
  }
  out += "$";
  return new RegExp(out);
}

function stripTrailingGlob(normPath) {
  let base = normPath;
  while (base.endsWith("/**") || base.endsWith("/*")) {
    base = base.replace(/\/(?:\*\*|\*)$/, "");
  }
  return base || ".";
}

function isRootPath(normPath) {
  return normPath === "." || normPath === "*" || normPath === "**";
}

function literalMatchesGlob(lit, glob) {
  const globRegex = globToRegex(glob);
  if (globRegex.test(lit)) return true;

  // Directory literal vs glob inside that directory (e.g. "src" vs "src/*.js" or "src/**/*.ts")
  if (glob.startsWith(`${lit}/`)) return true;

  // Directory literal inside a recursive "**" glob (e.g. "src/core" vs "src/**/*.js")
  const starStarIdx = glob.indexOf("**");
  if (starStarIdx >= 0) {
    const prefix = glob.slice(0, starStarIdx).replace(/\/+$/, "");
    if (!prefix || lit === prefix || lit.startsWith(`${prefix}/`)) {
      return true;
    }
  }

  // Recursive trailing glob base directory (e.g. "src/core/**" vs "src/core/audit.js")
  const base = stripTrailingGlob(glob);
  if (!base.includes("*") && (lit === base || lit.startsWith(`${base}/`))) {
    return true;
  }

  return false;
}

export function pathsOverlap(pathA, pathB) {
  const a = normalizeLanePath(pathA);
  const b = normalizeLanePath(pathB);
  if (!a || !b) return false;
  if (isRootPath(a) || isRootPath(b)) return true;
  if (a === b) return true;

  const baseA = stripTrailingGlob(a);
  const baseB = stripTrailingGlob(b);
  if (isRootPath(baseA) || isRootPath(baseB)) return true;

  const aWild = baseA.includes("*");
  const bWild = baseB.includes("*");

  if (!aWild && !bWild) {
    return baseA === baseB || baseB.startsWith(`${baseA}/`) || baseA.startsWith(`${baseB}/`);
  }
  if (!aWild && bWild) return literalMatchesGlob(baseA, baseB);
  if (aWild && !bWild) return literalMatchesGlob(baseB, baseA);

  // Both contain wildcards
  const prefixA = baseA.split("*")[0].replace(/\/+$/, "");
  const prefixB = baseB.split("*")[0].replace(/\/+$/, "");
  const recursiveA = baseA.includes("**");
  const recursiveB = baseB.includes("**");

  if (recursiveA || recursiveB) {
    if (!prefixA || !prefixB) return true;
    return prefixA === prefixB || prefixA.startsWith(`${prefixB}/`) || prefixB.startsWith(`${prefixA}/`);
  }

  // Shallow wildcards (e.g. "src/*.js" vs "src/*.ts"): compare parent directories and extension hints
  const dirA = baseA.includes("/") ? baseA.slice(0, baseA.lastIndexOf("/")) : ".";
  const dirB = baseB.includes("/") ? baseB.slice(0, baseB.lastIndexOf("/")) : ".";
  if (!dirA.includes("*") && !dirB.includes("*") && dirA !== dirB) return false;

  const fileA = baseA.includes("/") ? baseA.slice(baseA.lastIndexOf("/") + 1) : baseA;
  const fileB = baseB.includes("/") ? baseB.slice(baseB.lastIndexOf("/") + 1) : baseB;
  const extMatchA = fileA.match(/(\.[A-Za-z0-9]+)$/);
  const extMatchB = fileB.match(/(\.[A-Za-z0-9]+)$/);
  if (extMatchA && extMatchB && extMatchA[1] !== extMatchB[1]) return false;

  return true;
}

export function formatLaneMetadata({ lane = "", paths = [] } = {}) {
  const cleanLane = String(lane || "").trim();
  const cleanPaths = [];
  const seen = new Set();
  for (const p of Array.isArray(paths) ? paths : []) {
    const norm = normalizeLanePath(p);
    if (norm && !seen.has(norm)) {
      seen.add(norm);
      cleanPaths.push(norm);
    }
  }
  const lines = [];
  if (cleanLane) lines.push(`Lane: ${cleanLane}`);
  if (cleanPaths.length > 0) lines.push(`Paths: ${cleanPaths.join(", ")}`);
  return lines.join("\n");
}

export function extractLaneMetadata(text) {
  const src = String(text || "");
  const laneMatch = src.match(/^(?:[-*]\s*)?(?:\*\*)?Lane(?:\*\*)?:\s*(.+)$/im);
  const pathsMatch = src.match(/^(?:[-*]\s*)?(?:\*\*)?Paths(?:\*\*)?:\s*(.+)$/im);

  const lane = laneMatch ? laneMatch[1].replace(/\*\*/g, "").trim() || null : null;
  const rawPaths = pathsMatch
    ? pathsMatch[1]
        .replace(/\*\*/g, "")
        .split(",")
        .map((p) => normalizeLanePath(p))
        .filter(Boolean)
    : [];

  return { lane, paths: [...new Set(rawPaths)] };
}

export function parsePlanLanes(markdownContent) {
  const content = String(markdownContent || "");
  const sectionMatch = content.match(/## Work Lanes\s*\n([\s\S]*?)(?=\n## |\n---|$)/i);
  if (!sectionMatch) return [];

  const block = sectionMatch[1];
  const headingMatches = [...block.matchAll(/^###\s+(?:Lane:\s*)?(.+)$/gm)];
  const lanes = [];

  for (let i = 0; i < headingMatches.length; i++) {
    const name = headingMatches[i][1].trim();
    const start = headingMatches[i].index + headingMatches[i][0].length;
    const end = i + 1 < headingMatches.length ? headingMatches[i + 1].index : block.length;
    const body = block.slice(start, end).trim();

    const meta = extractLaneMetadata(body);
    const steps = [];
    for (const rawLine of body.split(/\r?\n/)) {
      const trimmed = rawLine.trim();
      if (!trimmed) continue;
      if (/^(?:[-*]\s*)?(?:\*\*)?Paths(?:\*\*)?:/i.test(trimmed)) continue;
      if (/^(?:[-*]\s*)?(?:\*\*)?Lane(?:\*\*)?:/i.test(trimmed)) continue;
      const stepMatch = trimmed.match(/^(?:\d+\.\s+|[-*]\s+(?:\[[ xX-]\]\s+)?)(.+)$/);
      if (stepMatch) {
        const step = stepMatch[1].trim();
        if (step && !/^_.*_$/.test(step)) steps.push(step);
      }
    }

    if (name) {
      lanes.push({ name, paths: meta.paths, steps });
    }
  }

  return lanes;
}

export function analyzeLaneOverlaps(items = []) {
  const normalized = (Array.isArray(items) ? items : []).map((item, idx) => {
    const meta = extractLaneMetadata(item?.description || "");
    const rawPaths = Array.isArray(item?.paths) && item.paths.length > 0 ? item.paths : meta.paths;
    const paths = [...new Set(rawPaths.map((p) => normalizeLanePath(p)).filter(Boolean))];
    const lane = String(item?.lane || meta.lane || item?.name || "").trim() || null;
    const id = String(item?.id || lane || item?.title || `item-${idx + 1}`).trim();
    const title = String(item?.title || item?.name || lane || id).trim();
    return { id, title, lane, paths };
  });

  const scoped = normalized.filter((item) => item.paths.length > 0);
  const unscoped = normalized
    .filter((item) => item.paths.length === 0)
    .map(({ id, title }) => ({ id, title }));

  const overlaps = [];
  const overlappingIds = new Set();

  for (let i = 0; i < scoped.length; i++) {
    for (let j = i + 1; j < scoped.length; j++) {
      const a = scoped[i];
      const b = scoped[j];
      const sharedPaths = [];

      for (const pathA of a.paths) {
        for (const pathB of b.paths) {
          if (pathsOverlap(pathA, pathB)) {
            sharedPaths.push({ pathA, pathB });
          }
        }
      }

      if (sharedPaths.length > 0) {
        overlappingIds.add(a.id);
        overlappingIds.add(b.id);
        overlaps.push({
          a: { id: a.id, title: a.title, lane: a.lane },
          b: { id: b.id, title: b.title, lane: b.lane },
          sharedPaths,
        });
      }
    }
  }

  const parallelSafeGroups = scoped
    .filter((item) => !overlappingIds.has(item.id))
    .map(({ id, title, lane, paths }) => ({ id, title, lane, paths }));

  const canParallelize = parallelSafeGroups.length >= 2 && overlaps.length === 0;
  const mode = canParallelize ? ORCHESTRATION_MODE.PARALLEL_LANES : ORCHESTRATION_MODE.SINGLE_THREAD;

  let recommendation;
  if (overlaps.length > 0) {
    const pairLabels = overlaps.slice(0, 3).map((o) => `${o.a.id} <-> ${o.b.id}`).join(", ");
    recommendation = `Path overlap detected (${pairLabels}). Overlapping edits cut success ~30% — run overlapping work sequentially in 1 thread, then verify integration + gates.`;
  } else if (canParallelize && unscoped.length > 0) {
    recommendation = `${parallelSafeGroups.length} disjoint scoped lanes are safe to run in parallel; keep the ${unscoped.length} unscoped item(s) single-threaded or add Paths first, then run integration checks + a fresh verifier.`;
  } else if (canParallelize) {
    recommendation = `${parallelSafeGroups.length} strictly disjoint lanes detected — safe to run in parallel without shared-file edits, followed by an integration check + fresh read-only verifier.`;
  } else if (normalized.length <= 1) {
    recommendation = "Single task ready — keep execution in 1 thread (fastest and lowest overhead).";
  } else {
    recommendation = "Tasks lack disjoint path scopes — default to 1 thread unless split into non-overlapping lanes.";
  }

  return {
    mode,
    parallelSafeCount: parallelSafeGroups.length,
    parallelSafeGroups,
    overlaps,
    unscoped,
    recommendation,
  };
}
