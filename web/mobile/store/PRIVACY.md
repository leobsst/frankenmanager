# FrankenManager app — Privacy policy

_Last updated: November 30, 2026_

FrankenManager is an open source app that lets you manage the FrankenManager instances you run on your own machines. It is built so that your data stays on your devices and your machines.

## What the app does with your data

- **No account, no tracking.** The app has no account, no advertising and no crash reporting, and does not track you. Nothing is sent to the developer.
- **Update notifications.** To tell you when a new version of FrankenManager is out for one of your machines, or a new version of the app, the app uses OneSignal, a push notification service. When the app starts, it registers this device with OneSignal: an identifier of this installation, the push token of Apple or Google once you allow notifications, the version of the app and the oldest FrankenManager version among your instances (a version number only: never their address, their name or what they hold). OneSignal also records when the app is opened and when a notification is received or opened. This data is not linked to your identity, is not used to track you, and serves only to send these notifications. Turn them off in the app's Settings › Notifications, or in the settings of your phone. OneSignal's privacy policy: https://onesignal.com/privacy_policy.
- **Your instances only.** The app talks only to the FrankenManager instances you add (their address on your network, or a public address you set up), over HTTPS. What it shows — projects, containers, logs, databases, storage — is read from those instances and stays between them and your device.
- **On your device.** The list of your instances (name and address) is kept in the app's storage. Session tokens are kept in the iOS Keychain (this device only, never synced) or the Android Keystore. Uninstalling the app deletes them; you can also revoke a device from the dashboard of the instance at any time.
- **Camera.** The camera is used only to scan the pairing QR code shown by the dashboard. No image is stored or sent.
- **Face ID / Touch ID / fingerprint.** When you turn on the lock of the app, the system checks your face or fingerprint itself: the app only gets a yes or no. No biometric data reaches the app, the instances or anyone else.
- **Local network.** Access to the local network is used only to reach your instances.

## Contact

Questions or requests: open an issue at https://github.com/leobsst/frankenphp-cli/issues.

---

## Français

_Dernière mise à jour : 30 novembre 2026_

FrankenManager est une app open source qui vous permet de piloter les instances FrankenManager que vous faites tourner sur vos propres machines. Elle est conçue pour que vos données restent sur vos appareils et vos machines.

### Ce que l’app fait de vos données

- **Pas de compte, pas de pistage.** L’app n’a ni compte, ni publicité, ni rapport de plantage, et ne vous piste pas. Rien n’est envoyé au développeur.
- **Notifications de mise à jour.** Pour vous prévenir quand une nouvelle version de FrankenManager est disponible pour une de vos machines, ou une nouvelle version de l’app, l’app utilise OneSignal, un service de notifications push. Au lancement, elle enregistre cet appareil auprès de OneSignal : un identifiant de cette installation, le jeton push d’Apple ou de Google une fois les notifications autorisées, la version de l’app et la plus ancienne version de FrankenManager parmi vos instances (un numéro de version seulement : jamais leur adresse, leur nom ni leur contenu). OneSignal enregistre aussi l’ouverture de l’app et la réception ou l’ouverture d’une notification. Ces données ne sont pas liées à votre identité, ne servent pas à vous pister, et servent uniquement à envoyer ces notifications. Désactivez-les dans Réglages › Notifications de l’app, ou dans les réglages de votre téléphone. Politique de confidentialité de OneSignal : https://onesignal.com/privacy_policy.
- **Seulement vos instances.** L’app ne parle qu’aux instances FrankenManager que vous ajoutez (leur adresse sur votre réseau, ou une adresse publique que vous avez configurée), en HTTPS. Ce qu’elle affiche — projets, conteneurs, journaux, bases de données, stockage — est lu sur ces instances et reste entre elles et votre appareil.
- **Sur votre appareil.** La liste de vos instances (nom et adresse) est gardée dans le stockage de l’app. Les jetons de session sont gardés dans le trousseau d’iOS (cet appareil uniquement, jamais synchronisés) ou dans le Keystore d’Android. Désinstaller l’app les supprime ; vous pouvez aussi déconnecter un appareil depuis le dashboard de l’instance à tout moment.
- **Appareil photo.** L’appareil photo sert uniquement à scanner le QR code d’appairage affiché par le dashboard. Aucune image n’est gardée ni envoyée.
- **Face ID / Touch ID / empreinte.** Quand vous activez le verrouillage de l’app, le système vérifie lui-même votre visage ou votre empreinte : l’app reçoit seulement un oui ou un non. Aucune donnée biométrique n’atteint l’app, les instances ni personne d’autre.
- **Réseau local.** L’accès au réseau local sert uniquement à joindre vos instances.

### Contact

Questions ou demandes : ouvrez une issue sur https://github.com/leobsst/frankenphp-cli/issues.
