import { ApiError } from "./errors";

export type Cursor = {
  createdAt: string;
  id: string;
};

export type PageQuery = {
  limit: number;
  cursor: Cursor | null;
};

export function parsePageQuery(query: Record<string, unknown>): PageQuery {
  const rawLimit = query.limit === undefined ? 20 : Number(query.limit);
  if (!Number.isInteger(rawLimit) || rawLimit < 1 || rawLimit > 100) {
    throw new ApiError(400, "invalid_request", "limit must be an integer between 1 and 100");
  }

  if (query.cursor === undefined || query.cursor === "") {
    return { limit: rawLimit, cursor: null };
  }
  if (typeof query.cursor !== "string") {
    throw new ApiError(400, "invalid_request", "cursor must be a string");
  }

  try {
    const decoded = JSON.parse(Buffer.from(query.cursor, "base64url").toString("utf8")) as Cursor;
    if (!decoded.createdAt || !decoded.id) {
      throw new Error("missing fields");
    }
    return { limit: rawLimit, cursor: decoded };
  } catch {
    throw new ApiError(400, "invalid_request", "cursor is invalid");
  }
}

export function encodeCursor(createdAt: Date | string, id: string): string {
  // Keep the timestamp as Postgres emitted it. Truncating to JS milliseconds
  // makes the next page overlap the last row of the previous page.
  const stamp = createdAt instanceof Date ? createdAt.toISOString() : createdAt;
  return Buffer.from(JSON.stringify({ createdAt: stamp, id }), "utf8").toString("base64url");
}

export function pageResult<T extends { id: string; created_at: Date | string; cursor_ts?: string }>(
  rows: T[],
  limit: number,
) {
  const hasMore = rows.length > limit;
  const sliced = hasMore ? rows.slice(0, limit) : rows;
  const last = sliced[sliced.length - 1];
  const data = sliced.map(({ cursor_ts: _cursor, ...row }) => row);
  return {
    data,
    pagination: {
      limit,
      next_cursor: hasMore && last ? encodeCursor(last.cursor_ts ?? last.created_at, last.id) : null,
    },
  };
}
