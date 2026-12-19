#!/usr/bin/env bash
# bd-dev.sh — MariaDB de développement dans Docker.
#
# @author Bibiane Gagné-Caron
# @date   2026-12-18
# @cours  420-M54, TP2
#
# Hors du cluster, avec la même image que le StatefulSet. Écoute sur 127.0.0.1:3306 seulement; les données restent dans le volume echecs-bd.
# Les mots de passe viennent de cles/ (scripts/generer-cles.sh).
#
# Chaîne de connexion (go-sql-driver/mysql) :
#   echecs:<cles/BD_MOT_DE_PASSE>@tcp(127.0.0.1:3306)/echecs?parseTime=true&clientFoundRows=true
#
# Arrêter :          docker stop echecs-bd
# Remettre à zéro :  docker rm -f echecs-bd && docker volume rm echecs-bd
set -euo pipefail
cd "$(dirname "$0")/.."

# Sous Git Bash, empêche "echecs-bd:/var/lib/mysql" d'être converti en chemin Windows.
export MSYS_NO_PATHCONV=1

if docker container inspect echecs-bd >/dev/null 2>&1; then
  docker start echecs-bd
else
  docker run -d --name echecs-bd \
    -p 127.0.0.1:3306:3306 \
    -e MARIADB_DATABASE=echecs \
    -e MARIADB_USER=echecs \
    -e MARIADB_PASSWORD="$(cat cles/BD_MOT_DE_PASSE)" \
    -e MARIADB_ROOT_PASSWORD="$(cat cles/BD_ROOT_MOT_DE_PASSE)" \
    -v echecs-bd:/var/lib/mysql \
    mariadb:11.8
fi
