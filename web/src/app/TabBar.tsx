import { NavLink } from "react-router";
import { Icon } from "../ui/Icon";
import { navItems } from "./nav";

/** Phone navigation: a floating bar with the destinations and the round + that sends photos. */
export function TabBar({ onUpload }: { onUpload: () => void }) {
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
      <button type="button" className="fab" aria-label="Enviar fotos" onClick={onUpload}><Icon name="plus" /></button>
    </nav>
  );
}
