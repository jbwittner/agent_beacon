#!/usr/bin/env python3
"""Envoie des messages à la vraie carte par le port série USB.

Outil de test côté hôte : il joue le rôle de l'ordinateur qui alimente le
Beacon, avec les mêmes scénarios que le simulateur (scenarios/*.txt).
Tout ce que la carte renvoie est affiché, préfixé par « < ».

Usage (via ./dev.sh send, qui utilise le Python de PlatformIO et pyserial) :

    ./dev.sh send scenarios/parcours.txt   rejoue un scénario
    ./dev.sh send                          mode interactif : une ligne JSON
                                           tapée = un message ; battement
                                           automatique toutes les 10 s

Options : --port /dev/cu.usbmodemXXXX (sinon détecté), --shot-pause N
(secondes de pause sur chaque @shot, 4 par défaut).

Commandes de scénario, comme dans le simulateur (voir sim/main_sim.cpp) :
    {...}           message envoyé tel quel
    // texte        commentaire
    @wait <ms>      attend, en temps réel
    @shot <nom>     pause pour regarder l'écran (pas de capture sur la carte)
    @touch <x> <y>  ignoré : il faut toucher l'écran soi-même
    @quit           arrête le scénario
"""

import argparse
import glob
import sys
import threading
import time

import serial

BAUD = 115200
HEARTBEAT_S = 10  # comme l'hôte réel : la carte se déconnecte après 60 s
READY_LINE = "# pret"
READY_TIMEOUT_S = 4  # démarrage complet de la carte : ~1 s


def find_port():
    ports = sorted(glob.glob("/dev/cu.usbmodem*"))
    if not ports:
        sys.exit("Aucune carte trouvée (/dev/cu.usbmodem*). Brancher la carte ou passer --port.")
    if len(ports) > 1:
        print(f"# plusieurs ports, on prend {ports[0]} : {', '.join(ports)}")
    return ports[0]


def open_port(path):
    # DTR et RTS restent bas pour ne pas mettre la carte en mode téléchargement.
    # Sur macOS, l'ouverture du port redémarre tout de même la carte : voir
    # wait_until_ready().
    port = serial.Serial()
    port.port = path
    port.baudrate = BAUD
    port.timeout = 0.2
    port.dtr = False
    port.rts = False
    port.open()
    return port


def print_board_output(port, stop, ready):
    """Affiche en continu ce que la carte envoie, et signale `ready` quand
    elle annonce la fin de son démarrage."""
    buffer = b""
    while not stop.is_set():
        try:
            chunk = port.read(256)
        except (serial.SerialException, OSError):
            if not stop.is_set():  # sinon c'est nous qui fermons le port
                print("< (port fermé : carte débranchée ?)", flush=True)
            return
        buffer += chunk
        while b"\n" in buffer:
            line, buffer = buffer.split(b"\n", 1)
            text = line.decode("utf-8", "replace").rstrip("\r")
            if text:
                print(f"< {text}", flush=True)
            if text.startswith(READY_LINE):
                ready.set()


def wait_until_ready(ready):
    """Ouvrir le port redémarre la carte : ce qui serait envoyé pendant son
    démarrage serait perdu. On attend donc « # pret ». Si la carte ne
    redémarre pas (elle tournait déjà), le délai expire et on continue."""
    if not ready.wait(READY_TIMEOUT_S):
        print(f"# pas de « {READY_LINE} » en {READY_TIMEOUT_S} s : on suppose la carte déjà prête", flush=True)


class Sender:
    def __init__(self, port, shot_pause):
        self.port = port
        self.shot_pause = shot_pause
        self.lock = threading.Lock()  # le battement et le scénario écrivent tous deux

    def send(self, json_line):
        print(f"> {json_line}", flush=True)
        with self.lock:
            self.port.write(json_line.encode("utf-8") + b"\n")

    def run_line(self, line):
        """Exécute une ligne de scénario. Rend False sur @quit."""
        text = line.strip()
        if not text or text.startswith("//"):
            return True
        if not text.startswith("@"):
            self.send(text)
            return True

        command, _, argument = text.partition(" ")
        if command == "@wait":
            time.sleep(int(argument) / 1000)
        elif command == "@shot":
            print(f"# --- regarder l'écran : {argument} ({self.shot_pause} s)", flush=True)
            time.sleep(self.shot_pause)
        elif command == "@touch":
            print(f"# @touch ignoré sur la carte : toucher l'écran soi-même ({argument})")
        elif command == "@quit":
            return False
        else:
            print(f"# commande inconnue : {text}")
        return True


def heartbeat(sender, stop):
    while not stop.wait(HEARTBEAT_S):
        sender.send("{}")


def main():
    parser = argparse.ArgumentParser(description="Envoie des messages au Beacon par USB.")
    parser.add_argument("scenario", nargs="?", help="fichier de scénario ; sans fichier : mode interactif")
    parser.add_argument("--port", help="port série (par défaut : premier /dev/cu.usbmodem*)")
    parser.add_argument("--shot-pause", type=float, default=4, help="pause en secondes sur chaque @shot")
    args = parser.parse_args()

    path = args.port or find_port()
    port = open_port(path)
    print(f"# connecté à {path}")

    stop = threading.Event()
    ready = threading.Event()
    threading.Thread(target=print_board_output, args=(port, stop, ready), daemon=True).start()
    wait_until_ready(ready)
    sender = Sender(port, args.shot_pause)

    try:
        if args.scenario:
            with open(args.scenario, encoding="utf-8") as scenario:
                for line in scenario:
                    if not sender.run_line(line):
                        break
            time.sleep(0.5)  # laisse arriver les dernières réponses
        else:
            print("# mode interactif : une ligne JSON ou @commande par message, Ctrl-D pour quitter")
            threading.Thread(target=heartbeat, args=(sender, stop), daemon=True).start()
            for line in sys.stdin:
                if not sender.run_line(line):
                    break
    except KeyboardInterrupt:
        pass
    finally:
        stop.set()
        port.close()


if __name__ == "__main__":
    main()
