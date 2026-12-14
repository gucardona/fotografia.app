/** The signed-in user, as /api/me and /api/auth/login return it. */
export interface User {
  id: number;
  name: string;
  email: string;
}

/** The answer of GET /api/me. */
export interface Me {
  user: User;
}
