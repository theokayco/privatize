import type { Domain, DomainList, Source } from "./index.js";

export declare class OfflineLookup {
  constructor(snapshot: object);
  readonly list_version: string;
  readonly map_version: string | null;
  readonly updated_at: string;
  readonly sources: Source[];
  readonly companyCount: number;
  /** The same answer GET /v1/domain/{host} gives, worked out on this machine. */
  lookupDomain(host: string): Promise<Domain>;
  /** The same answer POST /v1/domains gives, worked out on this machine. */
  lookupDomains(hosts: string[]): Promise<DomainList>;
}

/** A path to a .json.gz (or .json) file, its bytes, an already-parsed snapshot, or nothing to download it. */
export declare function loadSnapshot(
  source?: string | URL | Uint8Array | ArrayBuffer | object | null,
  options?: DownloadOptions,
): Promise<OfflineLookup>;

export interface DownloadOptions { baseUrl?: string; apiKey?: string; fetch?: typeof fetch; saveTo?: string; timeout?: number; }

export declare function downloadSnapshot(options?: DownloadOptions): Promise<Uint8Array>;
