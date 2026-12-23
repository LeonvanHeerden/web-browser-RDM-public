---
id: files
title: Files, editor and transfers
section: Basics
order: 35
summary: The SFTP/FTP file manager, search in files, the text editor with AI, previews and server-to-server copy.
keywords: files, sftp, ftp, ftps, upload, download, editor, edit, search, find, transfer, copy, server to server, preview, permissions, chmod, bookmark
ui: .fm-wrap, .fm-toolbar, #modal-editor, #modal-transfer, .ed-wrap
open: help:files
---
SFTP, FTP and FTPS connections open a file manager; on an SSH connection use **📂 Files** in the terminal's title bar.

## Browse and manage
- Click a part of the **path bar** to jump there, or click empty space and type a path. **↑** goes up, **⟳** (F5) refreshes.
- Drag files from your computer into the window to **upload**; right-click → **Download** (folders as ZIP).
- An upload or copy over a file of up to 16 MB changes its content and keeps the file itself: its owner, permissions, ACL and hard links, and a single file mounted into a container shows the new content there. A larger file is replaced by a new one with the same name, owner and permissions; restart a container that has it mounted.
- Right-click for rename, delete, new folder or file, permissions, copy path, **Preview** (images, video, PDF, text) and **Edit**.
- Deleting a symbolic link removes only the link, not what it points to.
- **★** bookmarks deep folders per server, folder, tag or for all servers.

## Search in files
The search box filters the current folder as you type (`*.log`, `nginx*.conf`). **Enter** searches all subfolders on the server; results stream in and can be stopped. ▾ adds content search, size and date filters.

## Text editor
Opens text files up to 5 MB: syntax highlighting, **Ctrl+F / Ctrl+H** find and replace, **Ctrl+G** go to line, *Check JSON*, **Ctrl+S** save. Saving detects when somebody else changed the file meanwhile. **✦ AI** in the editor opens the file assistant: it reviews or explains the file and proposes changes as a diff you approve.

## Server-to-server transfer
**⚡ Transfer** copies files and folders from one SSH/SFTP server directly to another, through WRM and not through your browser. Choose what happens when a file exists (ask, overwrite, skip, overwrite if newer). An existing file is replaced only when its copy is complete. Every transfer is listed with its SHA-256 in the audit.
