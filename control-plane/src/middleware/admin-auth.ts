import type { NextFunction, Request, Response } from "express";
import { ApiError, sendError } from "../errors";

export function adminAuth(adminApiKey: string) {
  return (req: Request, res: Response, next: NextFunction) => {
    const header = req.header("x-admin-key") ?? "";
    const bearer = req.header("authorization") ?? "";
    const token = header || (bearer.toLowerCase().startsWith("bearer ") ? bearer.slice(7).trim() : "");
    if (!token || token !== adminApiKey) {
      sendError(res, new ApiError(401, "unauthorized", "missing or invalid admin credentials"));
      return;
    }
    next();
  };
}
