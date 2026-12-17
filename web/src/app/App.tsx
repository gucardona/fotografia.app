import { Navigate, Route, Routes } from "react-router";
import { Album } from "../pages/Album";
import { Albums } from "../pages/Albums";
import { Folder } from "../pages/Folder";
import { Fotos } from "../pages/Fotos";
import { Gallery } from "../pages/Gallery";
import { Links } from "../pages/Links";
import { Login } from "../pages/Login";
import { Settings } from "../pages/Settings";
import { Trash } from "../pages/Trash";
import { Shell } from "./Shell";

export function App() {
  return (
    <Routes>
      <Route path="/login" element={<Login />} />
      <Route element={<Shell />}>
        <Route index element={<Gallery />} />
        <Route path="pasta/:id" element={<Folder />} />
        <Route path="fotos" element={<Fotos />} />
        <Route path="albuns" element={<Albums />} />
        <Route path="albuns/:id" element={<Album />} />
        <Route path="links" element={<Links />} />
        <Route path="lixeira" element={<Trash />} />
        <Route path="ajustes" element={<Settings />} />
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  );
}
