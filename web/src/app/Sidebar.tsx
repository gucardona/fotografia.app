import { Link, NavLink } from "react-router";
import { Icon } from "../ui/Icon";
import { useApp } from "./context";
import { navItems } from "./nav";

/** Desktop navigation: the app name, the destinations and the profile, which leads to Ajustes. */
export function Sidebar() {
  const { user } = useApp();
  return (
    <aside className="sidebar" aria-label="Barra lateral">
      <p className="brand">fotografia</p>
      <nav aria-label="Navegação">
        {navItems.map((item) => (
          <NavLink key={item.to} to={item.to} end={item.end}>
            <Icon name={item.icon} />
            {item.label}
          </NavLink>
        ))}
      </nav>
      <div className="grow" />
      <Link className="profile" to="/ajustes" aria-label="Ajustes">
        <span className="avatar">{user.name[0]?.toUpperCase()}</span>
        <span>{user.name}<small>Ajustes</small></span>
      </Link>
    </aside>
  );
}
