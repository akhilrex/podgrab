
[![MIT License][license-shield]][license-url]

<br />
<p align="center">
  <h1 align="center" style="margin-bottom:0px">Podgrab</h1>
  <p align="center">Current Version - 2026.12.20</p>

  <p align="center">
    A self-hosted podcast manager to download episodes as soon as they become live
    <br />
    <br />
    <a href="https://github.com/kmagameguy/podgrab/issues">Report Bug</a>
    ·
    <a href="https://github.com/kmagameguy/podgrab/issues">Request Feature</a>
        ·
    <a href="Screenshots.md">Screenshots</a>
  </p>
</p>

## Table of Contents

- [About the Project](#about-the-project)
  - [Motivation](#motivation)
  - [Built With](#built-with)
  - [Features](#features)
- [Installation](#installation)
- [License](#license)
- [Roadmap](#roadmap)
- [Contact](#contact)

<!-- ABOUT THE PROJECT -->

## About The Project

Podgrab is a is a self-hosted podcast manager which automatically downloads latest podcast episodes. It is a light-weight application built using GO.

It works best if you already know which podcasts you want to monitor. However there is a podcast search system powered by iTunes built into Podgrab

*Developers Note: This project is a fork of [akhilrex/podgrab](https://github.com/akhilrex/podgrab) and is under semi-active development again.*


### Motivation

I've been using podgrab for a number of years, so my backlog of episodes and configuration is fairly extensive. Instead of switching to some other self-hosted podcast manager I figured I'd try to take up maintenance of this project.

![Product Name Screen Shot][product-screenshot]
[More Screenshots](Screenshots.md)

### Built With

- [Go](https://golang.org/)
- [Go-Gin](https://github.com/gin-gonic/gin)
- [GORM](https://github.com/go-gorm/gorm)
- [SQLite](https://www.sqlite.org/index.html)

### Features
- Download/Archive complete podcast
- Auto-download new episodes
- Tag/Label podcasts into groups
- Download on demand
- Podcast Discovery - Search and Add podcasts using iTunes API
- Full-fledged podcast player - Play downloaded files or stream from original source. Play single episodes, full podcasts and podcast groups(tags)
- Add using direct RSS feed URL / OMPL import / Search
- Basic Authentication
- Existing episode file detection - Prevent re-downloading files if already present
- Easy OPML import/export
- Customizable episode names
- Dark Mode
- Self Hosted / Open Source
- Docker support

## Installation

The easiest way to run Podgrab is to run it as a docker container.

### Using Docker

Simple setup without mounted volumes (for testing and evaluation)

```sh
  docker run -d -p 8080:8080 --name=podgrab kmagameguy/podgrab
```

Binding local volumes to the container

```sh
   docker run -d -p 8080:8080 --name=podgrab -v "/host/path/to/assets:/assets" -v "/host/path/to/config:/config"  kmagameguy/podgrab
```

### Using Docker-Compose

Modify the docker compose file provided [here](https://github.com/kmagameguy/podgrab/blob/master/docker-compose.yml) to update the volume and port binding and run the following command

```yaml
services:
  podgrab:
    image: ghcr.io/kmagameguy/podgrab
    container_name: podgrab
    environment:
      - CHECK_FREQUENCY=240
     # - PASSWORD=password     ## Uncomment to enable basic authentication, username = podgrab
     # - PODCASTINDEX_KEY=your-key ## Optional: enables PodcastIndex search (free API credentials from podcastindex.org)
     # - PODCASTINDEX_SECRET=your-secret
    volumes:
      - /path/to/config:/config
      - /path/to/data:/assets
    ports:
      - 8080:8080
    restart: unless-stopped
```

```sh
   docker-compose up -d
```
### Build from Source / Ubuntu Installation

Although personally I feel that using the docker container is the best way of using and enjoying something like Podgrab, a lot of people in the community are still not comfortable with using Docker and wanted to host it natively on their Linux servers. Follow the link below to get a guide on how to build Podgrab from source.

[Build from source / Ubuntu Guide](docs/ubuntu-install.md)

### Environment Variables

| Name            | Description                                                             | Default |
| --------------- | ----------------------------------------------------------------------- | ------- |
| CHECK_FREQUENCY | How frequently to check for new episodes and missing files (in minutes) | 30      |
| PASSWORD        | Set to some non empty value to enable Basic Authentication, username `podgrab`|(empty)|
| PODCASTINDEX_KEY, PODCASTINDEX_SECRET | Your own PodcastIndex API credentials (free from podcastindex.org). PodcastIndex search is only offered when both are set; iTunes search always works | (empty) |
| PORT            | Change the internal port of the application. If you change this you might have to change your docker configuration as well | (empty) |  

### Setup

- Enable *websocket support* if running behind a reverse proxy. This is needed for the "Add to playlist" functionality.
- Go through the settings page once and change relevant settings before adding podcasts.

## License

Distributed under the GPL-3.0 License. See `LICENSE` for more information.

## Roadmap

- [x] Basic Authentication
- [x] Append Date to filename
- [x] iTunes Search
- [x] Existing episodes detection (Will not redownload if files exist even with a fresh install)
- [x] Downloading/downloaded indicator
- [x] Played/Unplayed Flag
- [x] OPML import
- [x] OPML export
- [x] In built podcast player
- [ ] Set ID3 tags if not set 
- [ ] Filtering and Sorting options
- [ ] Native installer for Windows/Linux/MacOS

## Contact

Project Link: [https://github.com/kmagameguy/podgrab](https://github.com/kmagameguy/podgrab)

[license-shield]: https://img.shields.io/github/license/kmagameguy/podgrab.svg?style=flat-square
[license-url]: https://github.com/kmagameguy/podgrab/blob/master/LICENSE.txt
[product-screenshot]: images/screenshot.jpg
