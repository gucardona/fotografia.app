import { NavLink } from "react-router";
import { Icon } from "../ui/Icon";
import { navItems } from "./nav";

/** Phone navigation: a floating bar with the destinations. */
export function TabBar() {
  return (
    <nav className="tabbar" aria-label="Navegação">
      <div className="tabbar-pill">
        {navItems.map((item) => (
          <NavLink key={item.to} to={item.to} end={item.end}>
            <Icon name={item.icon} />
            <span className="tab-label">{item.label}</span>
          </NavLink>
        ))}
      </div>
    </nav>
  );
}
