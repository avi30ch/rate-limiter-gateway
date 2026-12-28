import type { NextFunction, Request, Response } from "express";

export type ErrorCode =
  | "unauthorized"
  | "invalid_request"
  | "not_found"
  | "conflict"
  | "internal_error";

export class ApiError extends Error {
  status: number;
  code: ErrorCode;
  details?: unknown;

  constructor(status: number, code: ErrorCode, message: string, details?: unknown) {
    super(message);
    this.status = status;
    this.code = code;
    this.details = details;
  }
}

export function sendError(res: Response, err: ApiError) {
  const body: { error: { code: ErrorCode; message: string; details?: unknown } } = {
    error: {
      code: err.code,
      message: err.message,
    },
  };
  if (err.details !== undefined) {
    body.error.details = err.details;
  }
  res.status(err.status).json(body);
}

export function notFoundHandler(_req: Request, res: Response) {
  sendError(res, new ApiError(404, "not_found", "route not found"));
}

export function errorHandler(err: unknown, _req: Request, res: Response, _next: NextFunction) {
  if (err instanceof ApiError) {
    sendError(res, err);
    return;
  }
  console.error(err);
  sendError(res, new ApiError(500, "internal_error", "internal server error"));
}
