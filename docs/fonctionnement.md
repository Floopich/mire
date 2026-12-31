# Fonctionnement

## État de la ligne

Mire relève le modem toutes les 10 minutes, et toutes les minutes pendant le quart d'heure qui suit un incident. Un relevé manqué est retenté une minute plus tard. Chaque canal est classé selon les seuils de l'opérateur : bon, toléré, à surveiller ou critique.

- **Erreurs** : jugées sur les dernières 24 heures. Un canal est signalé à partir de 1 000 erreurs non corrigées et d'une part notable de ses erreurs.
- **SNR d'un canal OFDM** : comparé aussi à la valeur médiane du canal sur 30 jours, dès trois jours d'historique. Les pas sont les minimums de CableLabs : 41 dB pour le 4096QAM, 37 pour le 2048QAM, 34 pour le 1024QAM, 30,5 pour le 512QAM, 27 pour le 256QAM. Un pas sous l'habitude est toléré, deux sont à surveiller.
- **Mesure douteuse** : un canal OFDM qui s'écarte de plus de 10 dB de ses voisins, alors que la réception est excellente.
- **Modulation habituelle OFDMA** : à déclarer dans les réglages si votre segment reste en basse modulation. Un cran en dessous : à surveiller ; deux crans : critique.

Sous le verdict, **Pourquoi ce verdict** liste chaque mesure hors plage : sa valeur, le seuil franchi et depuis quand. La date se lit dans l'historique, à l'intervalle des relevés près ; avant le début de l'historique ou après une interruption des relevés, Mire n'en donne qu'une borne (« depuis au moins »). La page de chaque canal reprend ses mesures et leurs seuils.

Les canaux hors plage s'affichent sous **À surveiller** ; la liste complète est repliée sous le verdict. Le menu mène à la ligne, à Internet, à l'**historique** (événements, chronologie, tendance, rapport et relevés complets), au modem et aux réglages.

La page **Comprendre la ligne** détaille chaque mesure avec les seuils de l'opérateur et vos valeurs, le tableau complet des seuils et d'où ils viennent, et ce que Mire ne sait pas juger. Le rapport de la ligne reprend le tableau des seuils.

![Comprendre la ligne](images/comprendre.png)

## Journal

| Événement | Déclencheur |
|---|---|
| Changement d'état | la ligne change d'état ; la cause est nommée. Une dégradation s'inscrit aussitôt, une amélioration après 30 minutes sans rechute, à la date où elle a commencé |
| Redémarrage du modem | compteurs d'erreurs ou durée de fonctionnement remis à zéro |
| Redémarrage non effectué | durée de fonctionnement qui court toujours 10 minutes après une demande |
| Canal perdu, retrouvé | un canal disparaît du relevé, ou revient |
| Modulation | un canal change de modulation |
| Pic d'erreurs | plus de 1 000 erreurs non corrigées entre deux relevés |
| Saut de puissance | variation moyenne de plus de 2 dB (voie descendante) ou 3 dB (voie montante) entre deux relevés |
| Modem injoignable | deux relevés manqués de suite, seconds essais compris ; un modem qui répond sans donner de canal descendant est signalé comme tel |
| Micro-coupures répétées | 5 micro-coupures en une heure ; au plus un message par heure |

Vous pouvez ajouter des notes datées : « technicien passé », « connecteur remplacé ». Elles ne sont pas envoyées en notification et se gardent le temps de la durée de conservation, même datées d'avant le premier relevé.

## Internet

Toutes les 5 secondes, une sonde ouvre une connexion TCP vers `1.1.1.1`, `8.8.8.8` et `9.9.9.9` (port 443), sans rien transmettre. Une tentative est manquée quand aucune des trois ne répond.

- **Coupure** : 90 secondes de tentatives manquées de suite.
- **Micro-coupure** : au moins deux tentatives manquées de suite, sans atteindre 90 secondes. Sa durée est donnée à l'intervalle près, par exemple « entre 5 et 15 s ». Elles ne se voient qu'avec un intervalle de 30 secondes au plus.
- **Cause** : si le modem répond pendant la coupure, la ligne ; sinon, le réseau local.
- **Latence et pertes** : par tranches de 5 minutes.
- **Gigue** : variation moyenne de la latence d'une tentative réussie à la suivante. Elle gêne les appels vidéo et les jeux, souvent avant le débit.
- **Heure par heure** : 30 jours ramenés sur une journée, disponible après 3 jours.
- **Compensation légale (Belgique)** : pour une coupure de plus de 8 heures, 1 € dès 8 heures, 2 € dès 24 heures, puis 0,50 € par jour, ou un trentième de l'abonnement par jour entamé si c'est plus (loi du 13 juin 2005, article 113/2).
- **Débit** : voir [Intégrations](integrations.md#débit).

![Profil heure par heure](images/profil-horaire.png)

## Modem

Modèle, version du logiciel, état de la ligne câble, durée de fonctionnement et mode.

- **Mode routeur** : réseau local, Wi-Fi et appareils connectés, en lecture seule.
- **Redémarrage** : après confirmation. Internet, le Wi-Fi et le téléphone sont coupés 3 à 5 minutes. Une seule demande par tranche de 10 minutes, inscrite au journal. Mire constate ensuite le redémarrage, ou son absence, d'après la durée de fonctionnement du modem.

![Page Modem](images/modem.png)

## Chronologie

Tout ce que Mire mesure, sur une même période et le même axe du temps : état de la ligne, coupures, micro-coupures et événements, puissance descendante (la plus basse et la plus haute), SNR le plus bas, émission la plus forte, erreurs non corrigées, latence et gigue, débit et température quand ils sont mesurés. Ce qui arrive en même temps se lit d'un regard.

Un clic sur une courbe ouvre le **relevé** de ce moment : son verdict, jugé avec les seuils actuels, et chaque canal, avec les relevés précédent et suivant.

Les pages Chronologie, Internet et celles des canaux remontent dans le temps : « Période précédente », « Période suivante », « Revenir à maintenant ». L'adresse de la page garde la période affichée et se partage telle quelle.

## Tendance et météo

Moyennes journalières des canaux SC-QAM sur 30 jours, 90 jours ou un an, avec leur évolution par mois.

Avec la météo activée, la température est relevée toutes les 6 heures auprès d'[Open-Meteo](https://open-meteo.com), sans compte ; seule la position est envoyée. Après 14 jours, la page indique si la ligne suit la température.

## Rapport

Le bilan d'une période, à imprimer ou à enregistrer en PDF (Ctrl+P) :

- synthèse : temps passé dans chaque état, coupures et micro-coupures, redémarrages, canaux hors plage, erreurs ;
- détail de chaque canal ;
- débit médian ;
- coupures, avec la compensation estimée pour un opérateur belge, et journal.

Avec une **date d'intervention**, le rapport compare les 7, 14 ou 30 jours avant et après.

Chaque tableau se télécharge en CSV : heure locale ISO 8601, virgule entre les colonnes, point décimal ; les erreurs sont celles survenues depuis le relevé précédent.

**Archive de calibrage** : les canaux, les coupures et le journal de la période, sans adresse, identifiant, secret, numéro de série, débit ni notes. Jointe à une demande « Relevés pour le calibrage », elle aide à vérifier les seuils de l'opérateur.
