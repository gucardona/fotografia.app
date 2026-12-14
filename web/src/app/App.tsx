import { Navigate, Route, Routes } from "react-router";
import { Gallery } from "../pages/Gallery";
import { Login } from "../pages/Login";
import { Settings } from "../pages/Settings";
import { Soon } from "../pages/Soon";
import { Shell } from "./Shell";

export function App() {
  return (
    <Routes>
      <Route path="/login" element={<Login />} />
      <Route element={<Shell />}>
        <Route index element={<Gallery />} />
        <Route path="albuns" element={<Soon title="Álbuns" />} />
        <Route path="links" element={<Soon title="Links" />} />
        <Route path="lixeira" element={<Soon title="Lixeira" />} />
        <Route path="ajustes" element={<Settings />} />
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  );
}
