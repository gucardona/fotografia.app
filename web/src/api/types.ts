/** The signed-in admin, as /api/me and /api/session return it. */
export interface User {
  id: number;
  name: string;
}

/** The answer of GET /api/me. */
export interface Me {
  user: User;
}
