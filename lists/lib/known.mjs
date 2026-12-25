// Adds the data collectors our own company map names that the source lists miss, so naming a company as a data
// collector is enough to have it blocked. MIT License. No dependencies.
import { suffixes } from "./lookup.mjs";

/**
 * The data collectors' domains in the company map that neither list holds, sorted. `lists` is { collectorDomain,
 * collectorExact }; `leftOut` is { domain: why } for the ones that are named but not blocked (src/meta.json).
 */
export function missingCollectors(lists, companies, leftOut = {}) {
  const domain = new Set(lists.collectorDomain), exact = new Set(lists.collectorExact);
  return companies.filter((c) => c.data_collector).flatMap((c) => c.domains)
    .filter((d) => !Object.hasOwn(leftOut, d) && !exact.has(d) && !suffixes(d).some((s) => domain.has(s))).sort();
}

/** What's wrong with `leftOut`: each name needs a reason, and must be a data collector's domain in the map. */
export function leftOutProblems(companies, leftOut) {
  const collectors = new Set(companies.filter((c) => c.data_collector).flatMap((c) => c.domains));
  return Object.entries(leftOut).flatMap(([d, why]) => [
    ...(collectors.has(d) ? [] : [`${d}: in named_not_blocked, but it isn't a data collector's domain in the company map`]),
    ...(typeof why === "string" && why.trim() ? [] : [`${d}: in named_not_blocked without a reason`])]);
}
