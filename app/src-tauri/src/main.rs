// Evita abrir una consola en Windows en las builds de release.
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

fn main() {
    onda_lib::run()
}
