import * as React from "react";

export interface RemoteSearchOption {
  value: string;
  label: React.ReactNode;
  keywords?: string;
  disabled?: boolean;
}

/**
 * An option list that holds only the first page of a large table (users) and can
 * ask the backend for the rest; the select components call `search` when the
 * user types, so records beyond the first page can still be found.
 */
export type RemoteSearchOptions<T extends RemoteSearchOption = RemoteSearchOption> = T[] & {
  search?: (query: string) => Promise<T[]>;
};

export function withRemoteSearch<T extends RemoteSearchOption>(options: T[], search: (query: string) => Promise<T[]>): RemoteSearchOptions<T> {
  return Object.assign(options, {search});
}

/**
 * Merges the given options with what the backend returned for the search term.
 * Results are kept after the term changes, so the labels of picked values stay.
 */
export function useRemoteSearch<T extends RemoteSearchOption>(options: T[], query: string): T[] {
  const search = (options as RemoteSearchOptions<T>).search;
  // tied to the search function, so another organization starts from scratch
  const [state, setState] = React.useState<{search?: unknown; found: T[]}>({found: []});

  React.useEffect(() => {
    const term = query.trim();
    if (!search || term === "") {
      return;
    }
    let cancelled = false;
    const timer = setTimeout(() => {
      search(term)
        .then((results) => {
          if (cancelled || results.length === 0) {
            return;
          }
          setState((prev) => {
            const base = prev.search === search ? prev.found : [];
            const seen = new Set(base.map((option) => option.value));
            const added = results.filter((option) => !seen.has(option.value));
            return {search, found: [...base, ...added]};
          });
        })
        .catch(() => undefined);
    }, 300);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [search, query]);

  return React.useMemo(() => {
    if (state.search !== search || state.found.length === 0) {
      return options;
    }
    const seen = new Set(options.map((option) => option.value));
    return [...options, ...state.found.filter((option) => !seen.has(option.value))];
  }, [options, search, state]);
}
