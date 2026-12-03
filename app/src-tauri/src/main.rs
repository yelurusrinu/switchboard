// A release build on Windows is a GUI program: without this it opens a console window too.
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

fn main() {
    equal_work_manager_app_lib::run();
}
