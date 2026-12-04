![S&D Header](./data/readme_header.png)

---

<img align="right" width="120px" alt="Sales &amp; Dungeons" src="./data/preview.png">
<img width="100" alt="Sales &amp; Dungeons" src="./data/round_icon.png">

[![Discord](https://img.shields.io/discord/678654745803751579?label=discord)](https://discord.gg/5MUZEjc) [![GitHub Discussions](https://img.shields.io/github/discussions/BigJk/snd)](https://github.com/BigJk/snd/discussions) [![GitHub release (latest by date)](https://img.shields.io/github/v/release/BigJk/snd)](https://github.com/BigJk/snd/releases)

**Sales & Dungeons** — Thermal Printer as D&amp;D Utility.

With Sales & Dungeons you can create highly customizable handouts, quick reference and much more for your Dungeons and Dragons (or other PnP) Sessions.
Most Thermal Printer are small in size and can be taken with you and kept right at the gaming table. Use-cases range from printing out magic items, spells
or a letter that the group found to little character sheets of your players to use as DM note. The possibilities are nearly endless!

[Printer Setup](https://sales-and-dungeons.app/docs/printer/setup/) • [Tested Printer](https://sales-and-dungeons.app/docs/printer/models/) • [Wiki](https://sales-and-dungeons.app/docs/intro/)

**Important:** If you have trouble getting this to work it's best to drop by our [Discord](https://discord.gg/5MUZEjc).

![Screenshot](./data/screenshot.png)

![Screenshot Generator](./data/screenshot_gen.png)

![Screenshot AI](./data/screenshot_ai.png)

## Features

- Works on
  - Windows
  - Mac (Intel, M1)
  - Linux (x64, ARM64)
  - Raspberry Pi (ARMv6, ARMv7)
  - Android (Experimental)
  - Anything else go can be compiled on
- Extensive templating system through [Nunjucks](https://mozilla.github.io/nunjucks/)
- Extensive random generator system
- Various connection methods
  - Windows Direct Printing
  - Raw USB Printing
  - CUPS (Linux, Mac)
  - Serial
  - Network / TCP Printing (raw ESC/POS over Wi-Fi or Ethernet, all platforms)
  - Android USB Printing
- Import & Export templates and data sources
- Fast access to external [data sources](https://sales-and-dungeons.app/docs/data-source/) like Open5e (instant access to SRD monsters, spells and more)
- Import data from other sources:
  - CSV
  - [FoundryVTT](https://foundryvtt.com/) Modules
  - Fight Club 5e XML Format
  - 5eTools
- Access Community Templates, Generators & Data Sources from within the App
- AI LLM Support (OpenAI, OpenRouter, Custom Local)
  - Generate entries by prompt using the power of AI
  - Translate entries by prompt
  - Execute AI prompts in your templates and generators
  - Support for using Local LLMs (for example via [LM Studio](https://lmstudio.ai/)) or any custom endpoints that are compatible with OpenAI API
- Cloud sync for templates, generators and data sources

## 🖨️ Examples

<details>
 <summary>Some example prints</summary>
  
 ![image](https://github.com/user-attachments/assets/6d0bfcb6-3e45-40ab-8c47-ecfa1c3d22ec)
 
</details>

## 📁 Download

You can find the latest version on the release page:

- https://github.com/BigJk/snd/releases

### :apple: Mac

The mac bundles are not signed at the moment so you might face the following problems when opening the application:

#### It's not opening because it's from a unverified developer

If your mac is telling you that this app is from a unverified developer you can allow it via the "Privacy & Security" settings. More info: [Open a Mac app from an unidentified developer](https://support.apple.com/lv-lv/guide/mac-help/mh40616/mac)

#### It's not opening because the app "is damaged"

On M1, M2, etc. it can happen that the app is reported as damaged. Just copy Sales & Dungeons into your Applications folder and execute the following command to allow it to run:

```
xattr -d com.apple.quarantine "/Applications/Sales & Dungeons.app/"
```

### :whale: Docker

The headless version of Sales & Dungeons (using LibUSB) is also available via a docker container:

1. `docker pull ghcr.io/bigjk/snd:master` ([container](https://github.com/BigJk/snd/pkgs/container/snd))
2. `docker run -p 7123:7123 --device=/dev/bus/usb --group-add uucp -v /some/place/to/persist:/app/userdata ghcr.io/bigjk/snd:master`
   1. change `/some/place/to/persist` to a folder where the user data should be persisted to
   2. replace `/dev/bus/usb` with the device of your usb/serial printer
   3. replace `uucp` with a group (or gid) allowed to read the device file (use `$(stat -c "%g" /dev/bus/usb)` to get the right group)
3. Open `http://127.0.0.1:7123` in your favorite browser

<details><summary>Docker Compose Example</summary>

```
version: "3"
services:
  snd:
    image: ghcr.io/bigjk/snd:master
    ports:
      - "7123:7123"
    devices:
      - "/dev/bus/usb"
    group_add:
      - uucp
    volumes:
      - "/some/place/to/persist:/app/userdata"
```

</details>

## Printer Requirements

At the moment Sales & Dungeons only supports the [ESC/POS](https://en.wikipedia.org/wiki/ESC/P) (Epson Standard Code) control codes, which is still one of the most used control code set. Check if a thermal printer you are interested in mentions ESC/POS or Epson in the description or manual.

In general the rule of thumb is:

- Most cheap chinese thermal printer found on Amazon or AliExpress support it
- Most epson thermal printer obviously support it
- A lot of older Serial printer (like Metapace T-1) also support it

More specific information about tested printers can be found in the wiki: [Printer-Settings](https://sales-and-dungeons.app/docs/printer/models/)

### Network Printing (TCP)

ESC/POS printers with a Wi-Fi or Ethernet interface can be used directly over the network with the **TCP Printing** printer type. It works the same way on Windows, Linux, macOS, headless/Docker builds and Android: S&D opens a plain TCP connection to the printer and writes the generated ESC/POS data unmodified. No printer driver, Windows print spooler, CUPS installation, vendor SDK, USB or Bluetooth connection is needed.

Example configuration (Settings → Printer):

```
Type:     TCP Printing
Endpoint: 192.168.1.100:9100
Width:    576
```

- **Endpoint** is `host:port`. The host can be an IPv4 address, a hostname (for example `printer.local:9100`, if your system can resolve it) or an IPv6 address in brackets (`[2001:db8::1]:9100`). Port `9100` ("RAW" / "JetDirect" printing) is common, but check the manual or the network status sheet of your printer.
- **Width** is the printable width in dots, for example `576` for most 80 mm printers (72 mm printable at 203 dpi) or `384` for most 58 mm printers.
- The printer has to support raw ESC/POS over TCP. Printers that only offer IPP, HTTP or vendor specific XML protocols (like Epson ePOS-Print) are not supported by this printer type.
- The device running S&D and the printer have to be able to reach each other (same network or routed networks, no client isolation on the Wi-Fi). Using a fixed IP address for the printer is recommended.
- TCP printers are not discovered automatically, so the devices page won't list them. Enter the endpoint manually in the printer settings; this doesn't mean TCP printing is unsupported.
- A successful print in S&D means the data was delivered to the printer. It can't confirm that the printer actually printed it (for example if it is out of paper).
- Raw TCP printing is unencrypted and unauthenticated. Only use such printers in trusted networks and never expose port 9100 to the internet. Security features on the printer (for example disabled raw printing or "secure printing" settings) can block raw TCP jobs; S&D does not change any printer or system settings.

## How It Works

<img align="left" alt="Sales &amp; Dungeons" src="./data/work_graph.svg">

**Templates:** Templates are created in HTML (and CSS) in combination with the Nunjucks templating language. You can imagine
the templates as little websites. That makes it possible to use all the nice and convenient layout options that HTML and CSS
has to offer and even include any common framework you might need (e.g. Fontawesome for Icons).

**Rendered HTML:** After creating a template you can create entries with the data you want and print them.
Nunjucks will create the rendered HTML from the data you want to print.

**Rendered Image:** Then this HTML get's converted to an image. Currently this conversion is done by Chrome via the
Chrome Debug Protocol. Although Chrome seems like a huge overkill for just HTML-To-Image conversion it's the standard solution at the
moment because it supports most of the modern HTML and CSS features.

**ESC / POS Commands:** The last step before our awesome template hits the Printer is the conversion from the rendered image
to the "draw image" command of the printer.

**Printer:** The generated command will then be sent to the printer and printed. Now your template is ready to be used!

:tada: :tada: :tada:

## Printers, Templating & Building

If you want to see what printers were already tested, which settings they need, how the templates work or how you can build Sales & Dungeons yourself please visit the [**wiki**](https://sales-and-dungeons.app/docs/intro/).

## Thanks to all contributors ❤

<a href="https://github.com/BigJk/snd/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=BigJk/snd" />
</a>

## Found the project useful? :smiling_face_with_three_hearts:

[![ko-fi](https://ko-fi.com/img/githubbutton_sm.svg)](https://ko-fi.com/A0A763FPT)

## Credits

Icons used in the Sales & Dungeons Logo were made by [Smashicons](https://www.flaticon.com/authors/smashicons), [Good Ware](https://www.flaticon.com/authors/good-ware) from [www.flaticon.com](http://www.flaticon.com)
