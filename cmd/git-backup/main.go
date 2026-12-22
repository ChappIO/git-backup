package main

import (
	"crypto/tls"
	"flag"
	gitbackup "git-backup"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

var configFilePath = flag.String("config.file", "git-backup.yml", "The path to your config file.")
var targetPath = flag.String("backup.path", "backup", "The target path to the backup folder.")
var failAtEnd = flag.Bool("backup.fail-at-end", false, "Continue when a repository fails, retry the failed ones at the end with increasing delays, and only then fail.")
var bareClone = flag.Bool("backup.bare-clone", false, "Make bare clones without checking out the main branch.")
var printVersion = flag.Bool("version", false, "Show the version number and exit.")
var enableInsecure = flag.Bool("insecure", false, "Use this flag to disable verification of SSL/TLS certificates")

// Waiting times before each retry of the repositories that failed
var retryDelays = []time.Duration{1 * time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute}

type backupJob struct {
	repo       *gitbackup.Repository
	targetPath string
}

var Version = "dev"
var CommitHash = "n/a"
var BuildTimestamp = "n/a"

func main() {
	flag.Parse()
	log.Printf("inscure: %v", *enableInsecure)

	if *printVersion {
		log.Printf("git-backup, version %s (%s-%s)", Version, runtime.GOOS, runtime.GOARCH)
		log.Printf("Built %s (%s)", CommitHash, BuildTimestamp)
		os.Exit(0)
	}

	if *enableInsecure {
		http.DefaultTransport.(*http.Transport).TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}

	config := loadConfig()
	sources := config.GetSources()
	if len(sources) == 0 {
		log.Printf("Found a config file at [%s] but detected no sources. Are you sure the file is properly formed?", *configFilePath)
		os.Exit(111)
	}
	repoCount := 0
	var failed []backupJob
	backupStart := time.Now()
	for _, source := range sources {
		sourceName := source.GetName()
		log.Printf("=== %s ===", sourceName)
		if err := source.Test(); err != nil {
			log.Printf("Failed to verify connection to job [%s]: %s", sourceName, err)
			os.Exit(110)
		}
		repos, err := source.ListRepositories()
		if err != nil {
			log.Printf("Communication Error: %s", err)
			os.Exit(110)
		}
		for _, repo := range repos {
			log.Printf("Backing up %s", repo.FullName)
			targetPath := filepath.Join(*targetPath, sourceName, repo.FullName)
			err := os.MkdirAll(targetPath, os.ModePerm)
			if err != nil {
				log.Printf("Failed to create directory: %s", err)
				os.Exit(100)
			}
			err = repo.CloneInto(targetPath, *bareClone)
			if err != nil {
				log.Printf("Failed to back up %s: %s", repo.FullName, err)
				if *failAtEnd == false {
					os.Exit(100)
				}
				failed = append(failed, backupJob{repo, targetPath})
			}
			repoCount++
		}
	}
	failed = retryFailed(failed)
	log.Printf("Backed up %d repositories in %s, encountered %d errors", repoCount, time.Now().Sub(backupStart), len(failed))

	if len(failed) > 0 {
		os.Exit(100)
	}
}

// retryFailed retries only the given repositories with increasing delays and returns those that still fail.
func retryFailed(failed []backupJob) []backupJob {
	for i, delay := range retryDelays {
		if len(failed) == 0 {
			break
		}
		log.Printf("Retrying %d failed repositories in %s (retry %d/%d)", len(failed), delay, i+1, len(retryDelays))
		time.Sleep(delay)

		var stillFailing []backupJob
		for _, job := range failed {
			log.Printf("Backing up %s", job.repo.FullName)
			if err := job.repo.CloneInto(job.targetPath, *bareClone); err != nil {
				log.Printf("Failed to back up %s: %s", job.repo.FullName, err)
				stillFailing = append(stillFailing, job)
			}
		}
		failed = stillFailing
	}
	return failed
}

func loadConfig() gitbackup.Config {
	// try config file in working directory
	config, err := gitbackup.LoadFile(*configFilePath)
	if os.IsNotExist(err) {
		log.Println("No config file found. Exiting...")
		os.Exit(1)
	} else if err != nil {
		log.Printf("Error: %s", err)
		os.Exit(1)
	}
	return config
}
