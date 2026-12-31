<p align="center"><img src="internal/webview/assets/mire.svg" width="96" alt="Logo de Mire"></p>

<h1 align="center">Mire</h1>

<p align="center">Surveillance continue d'une ligne câble DOCSIS.</p>

![Vue d'ensemble de Mire](docs/images/vue-ensemble.png)

Mire relève les mesures du modem câble, les conserve et juge chaque canal selon les seuils de l'opérateur.

> **In English.** Mire monitors a DOCSIS cable line: it polls the modem, keeps every reading and rates each channel against the operator's thresholds. French interface; profiles for the VOO and Telenet networks (Belgium), custom profiles for any other operator, driver for the Technicolor CGA4233.

## Fonctionnalités

- **État de la ligne** : chaque canal classé bon, toléré, à surveiller ou critique, avec la mesure en cause, le seuil franchi et depuis quand.
- **Journal** : changements d'état, redémarrages, canaux perdus, pics d'erreurs, sauts de puissance, notes.
- **Chronologie** : état de la ligne, coupures, événements, signal, erreurs, latence, débit et température sur une même frise ; un clic ouvre le relevé de ce moment.
- **Internet** : coupures et micro-coupures, latence et gigue, débit (Speedtest Tracker ou passerelle UniFi).
- **Tendance** : évolution sur 30 jours à un an, avec la température extérieure.
- **Rapport** : bilan d'une période en PDF, comparaison avant et après une intervention, export CSV.
- **Modem** : informations, réseau domestique, redémarrage.
- **Notifications** : ntfy, Gotify, Discord, Telegram, Slack, mail, webhook.
- **Intégrations** : métriques Prometheus, Home Assistant par MQTT.
- **Sauvegarde** : une copie de la base chaque jour, sans mots de passe.
- **Sur téléphone** : installable comme une application.

## Aperçu

| | |
|---|---|
| ![Page Internet](docs/images/internet.png) | ![Tendance sur 90 jours](docs/images/tendance.png) |
| ![Rapport, avant et après une intervention](docs/images/rapport.png) | ![Journal des événements](docs/images/evenements.png) |

## Installation

`compose.yaml` :

```yaml
services:
  mire:
    image: ghcr.io/floopich/mire:latest
    container_name: mire
    restart: unless-stopped
    ports:
      - "1340:1340"
    volumes:
      - mire-data:/data
    read_only: true
    tmpfs:
      - /tmp:mode=1777
    cap_drop:
      - ALL
    security_opt:
      - no-new-privileges:true

volumes:
  mire-data:
```

`docker compose up -d`, puis `http://<machine>:1340` : essayez la démo, ou configurez Mire : mot de passe, opérateur, modem, puis options facultatives.

- **Mettre à jour** : `docker compose pull && docker compose up -d`.
- **Démo seule** : `docker run --rm -p 1340:1340 -e MIRE_DEMO=true ghcr.io/floopich/mire:latest`.
- **Sans Docker** : binaires Linux dans les [Releases](https://github.com/floopich/mire/releases), voir [Installation sans Docker](docs/configuration.md#installation-sans-docker).

## Modems et opérateurs

| Modem | Opérateur |
|---|---|
| Technicolor CGA4233 (firmware VOO) | VOO |
| Modem DOCSIS standard, par SNMP (expérimental, canaux SC-QAM) | tout modem câble qui publie ses tables DOCSIS en SNMP |

| Profil | Réseau |
|---|---|
| VOO / Orange | réseau VOO : Wallonie, une partie de Bruxelles |
| Telenet / Orange | réseau Telenet : Flandre, une partie de Bruxelles |
| Autre opérateur | relevés conservés, sans jugement de la ligne |
| [Profil personnel](docs/configuration.md#profil-personnel) | tout réseau, avec vos propres seuils |

Modem absent de la liste : essayez **Modem DOCSIS standard (SNMP)**, avec sa communauté dans le champ Identifiant (`public` est essayé aussi). Beaucoup de modems fournis par l'opérateur ferment le SNMP côté maison : s'il ne répond pas, choisissez « Autre modem », puis **Proposer mon modem** dans la page Modem : le rapport dit aussi si le modem répond en SNMP.

## Documentation

- [Fonctionnement](docs/fonctionnement.md)
- [Configuration](docs/configuration.md)
- [Intégrations](docs/integrations.md)
- [Contribuer](CONTRIBUTING.md)

## Licence

MIT, voir [LICENSE](LICENSE). Roboto Flex (SIL Open Font License 1.1) et Material Symbols (Apache License 2.0), licences dans `internal/webview/assets/`.
