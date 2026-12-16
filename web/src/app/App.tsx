import { Navigate, Route, Routes } from "react-router";
import { Album } from "../pages/Album";
import { Albums } from "../pages/Albums";
import { Folder } from "../pages/Folder";
import { Gallery } from "../pages/Gallery";
import { Login } from "../pages/Login";
import { Settings } from "../pages/Settings";
import { Soon } from "../pages/Soon";
import { Trash } from "../pages/Trash";
import { Shell } from "./Shell";

export function App() {
  return (
    <Routes>
      <Route path="/login" element={<Login />} />
      <Route element={<Shell />}>
        <Route index element={<Gallery />} />
        <Route path="pasta/:id" element={<Folder />} />
        <Route path="albuns" element={<Albums />} />
        <Route path="albuns/:id" element={<Album />} />
        <Route path="links" element={<Soon title="Links" text="Aqui ficarão os links para compartilhar pastas, álbuns e fotos." />} />
        <Route path="lixeira" element={<Trash />} />
        <Route path="ajustes" element={<Settings />} />
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  );
}
