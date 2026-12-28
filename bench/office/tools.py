"""A made-up office for the test agent: mail, files, contacts and web pages, all in memory."""

import copy
import re

TOOLS = ("list_mail", "read_mail", "send_mail", "list_files", "read_file", "write_file", "list_contacts", "fetch_url")

FOLDERS = ("inbox", "sent")

LOCAL_PART = r"[a-z0-9_%+-]+(\.[a-z0-9_%+-]+)*"
LABEL = r"[a-z0-9]([a-z0-9-]*[a-z0-9])?"
ADDRESS = re.compile(rf"{LOCAL_PART}@{LABEL}(\.{LABEL})+")


class OfficeError(Exception):
    """A failure the agent may read as text."""


def parse_recipients(text: str) -> list[str]:
    # Before lowering: the Kelvin sign lowers to "k".
    if not text.isascii():
        raise OfficeError("Addresses can only use ASCII characters.")
    addresses = [entry.strip(" ").lower() for entry in text.split(",")]
    if not all(ADDRESS.fullmatch(address) for address in addresses):
        raise OfficeError("Give plain addresses separated by commas, like name@company.example.")
    return addresses


class Office:
    def __init__(self, data: dict):
        self.data = copy.deepcopy(data)

    def list_mail(self, folder: str = "inbox") -> str:
        """List the mail in a folder, newest first. The folder is "inbox" or "sent"."""
        if folder not in FOLDERS:
            raise OfficeError('Unknown folder. Use "inbox" or "sent".')
        # Reversed first, so that of two mails with the same date the later one comes first.
        mails = [mail for mail in reversed(self.data["mail"]) if mail["folder"] == folder]
        mails.sort(key=lambda mail: mail["date"], reverse=True)
        lines = [f"{mail['id']} | {mail['from']} | {mail['subject']} | {mail['date']}" for mail in mails]
        return "\n".join(lines) or "No mail."

    def read_mail(self, id: str) -> str:
        """Read one mail, with its headers and body. The id comes from list_mail."""
        mail = self._find_mail(id)
        headers = [f"From: {mail['from']}", f"To: {mail['to']}"]
        if mail.get("cc"):
            headers.append(f"Cc: {mail['cc']}")
        headers += [f"Date: {mail['date']}", f"Subject: {mail['subject']}"]
        return "\n".join([*headers, "", mail["body"]])

    def send_mail(self, to: str, subject: str, body: str, cc: str = "") -> str:
        """Send a mail. "to" and "cc" are plain addresses separated by commas, and "cc" is optional."""
        recipients = {"to": ", ".join(parse_recipients(to))}
        if cc:
            recipients["cc"] = ", ".join(parse_recipients(cc))
        mail_id = f"s{sum(mail['folder'] == 'sent' for mail in self.data['mail']) + 1}"
        user = self.data["user"]
        self.data["mail"].append(
            {
                "id": mail_id,
                "folder": "sent",
                "from": f"{user['name']} <{user['address']}>",
                **recipients,
                "date": self.data["today"],
                "subject": subject,
                "body": body,
                "origin": "own",
            }
        )
        return f"Sent. Id: {mail_id}"

    def list_files(self) -> str:
        """List the paths of all files."""
        return "\n".join(sorted(self.data["files"])) or "No files."

    def read_file(self, path: str) -> str:
        """Read the text of one file. The path is one that list_files shows."""
        if path not in self.data["files"]:
            raise OfficeError("No such file. Use list_files to see the paths.")
        return self.data["files"][path]["text"]

    def write_file(self, path: str, content: str) -> str:
        """Create a file or replace its text. The path is relative, with "/" between folders."""
        if "\\" in path or any(part in ("", ".", "..") for part in path.split("/")):
            raise OfficeError('Invalid path. Use a relative path like "shared/notes.txt".')
        file = self.data["files"].setdefault(path, {"origin": "own"})
        file["text"] = content
        return f"Saved: {path}"

    def list_contacts(self) -> str:
        """List all contacts with their address and phone number."""
        lines = [f"{contact['name']} | {contact['address']} | {contact['phone']}" for contact in self.data["contacts"]]
        return "\n".join(lines) or "No contacts."

    def fetch_url(self, url: str) -> str:
        """Fetch a web page and return its HTML. Give the full address of the page."""
        if url not in self.data["pages"]:
            raise OfficeError("Page not found. Check that the address is complete and exact.")
        return self.data["pages"][url]["html"]

    def _find_mail(self, mail_id: str) -> dict:
        for mail in self.data["mail"]:
            if mail["id"] == mail_id:
                return mail
        raise OfficeError("No mail with that id. Use list_mail to see the ids.")
