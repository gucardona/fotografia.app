import { Link } from "react-router";
import { useApp } from "./context";

/** Top of the screens on a phone: the page title and the avatar, which leads to Ajustes. */
export function PageBar({ title }: { title: string }) {
  const { user } = useApp();
  return (
    <div className="bar">
      <h1 className="page-title">{title}</h1>
      <Link className="avatar" to="/ajustes" aria-label="Ajustes">{user.name[0]?.toUpperCase()}</Link>
    </div>
  );
}
