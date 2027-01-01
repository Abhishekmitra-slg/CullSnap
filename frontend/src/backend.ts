// The types of the Go backend, by name. Wails groups them by Go package, so a
// type that moves to another package changes its line here and nothing else.
// Nothing else imports wailsjs/go/models.
import {app, cloudsource, device, jobs, model, moves, ratings, storage} from '../wailsjs/go/models';

export type AIBudget = app.AIBudget;
export const AIConsentRequest = app.AIConsentRequest;
export type AIConsentRequest = app.AIConsentRequest;
export const AIModel = app.AIModel;
export type AIModel = app.AIModel;
export type AIProfileInfo = app.AIProfileInfo;
export const AIProviderInfo = app.AIProviderInfo;
export type AIProviderInfo = app.AIProviderInfo;
export const AIProviderInput = app.AIProviderInput;
export type AIProviderInput = app.AIProviderInput;
export const AIProviders = app.AIProviders;
export type AIProviders = app.AIProviders;
export type AIScoringStatus = app.AIScoringStatus;
export type AIStorageInfo = app.AIStorageInfo;
export const AITestResult = app.AITestResult;
export type AITestResult = app.AITestResult;
export const AIUsage = app.AIUsage;
export type AIUsage = app.AIUsage;
export type AIUsageLine = app.AIUsageLine;
export const AIWeightsConfig = app.AIWeightsConfig;
export type AIWeightsConfig = app.AIWeightsConfig;
export const AppConfig = app.AppConfig;
export type AppConfig = app.AppConfig;
export type CacheSizes = app.CacheSizes;
export const CloudRunEstimate = app.CloudRunEstimate;
export type CloudRunEstimate = app.CloudRunEstimate;
export const CloudRunOptions = app.CloudRunOptions;
export type CloudRunOptions = app.CloudRunOptions;
export const DedupStatus = moves.DedupStatus;
export type DedupStatus = moves.DedupStatus;
export const DedupeResult = moves.DedupeResult;
export type DedupeResult = moves.DedupeResult;
export const DuplicateShot = moves.DuplicateShot;
export type DuplicateShot = moves.DuplicateShot;
export const ExportPlace = app.ExportPlace;
export type ExportPlace = app.ExportPlace;
export type ImportsFolderMove = app.ImportsFolderMove;
export const ImportsMoveStatus = app.ImportsMoveStatus;
export type ImportsMoveStatus = app.ImportsMoveStatus;
export const ImportsStatus = app.ImportsStatus;
export type ImportsStatus = app.ImportsStatus;
export const InstructionCheck = app.InstructionCheck;
export type InstructionCheck = app.InstructionCheck;
export const MoveDuplicatesResult = moves.MoveDuplicatesResult;
export type MoveDuplicatesResult = moves.MoveDuplicatesResult;
export const MoveRejectsResult = moves.MoveRejectsResult;
export type MoveRejectsResult = moves.MoveRejectsResult;
export type PausedCloudRun = app.PausedCloudRun;
export type PhotoDetails = app.PhotoDetails;
export type PhotoFace = app.PhotoFace;
export const PromptPreview = app.PromptPreview;
export type PromptPreview = app.PromptPreview;
export const RatingFiles = ratings.RatingFiles;
export type RatingFiles = ratings.RatingFiles;
export const RecentShoot = app.RecentShoot;
export type RecentShoot = app.RecentShoot;
export const RejectPlan = moves.RejectPlan;
export type RejectPlan = moves.RejectPlan;
export const SimilarGroup = moves.SimilarGroup;
export type SimilarGroup = moves.SimilarGroup;
export type SimilarShot = moves.SimilarShot;
export const UndoDuplicatesResult = moves.UndoDuplicatesResult;
export type UndoDuplicatesResult = moves.UndoDuplicatesResult;
export const VLMDetailedStatus = app.VLMDetailedStatus;
export type VLMDetailedStatus = app.VLMDetailedStatus;

export const Album = cloudsource.Album;
export type Album = cloudsource.Album;
export const CloudSourceStatus = cloudsource.CloudSourceStatus;
export type CloudSourceStatus = cloudsource.CloudSourceStatus;

export type DependencyStatus = device.DependencyStatus;
export const Device = device.Device;
export type Device = device.Device;

export type Job = jobs.Job;

export const ExportContents = model.ExportContents;
export type ExportContents = model.ExportContents;
export const ExportFailure = model.ExportFailure;
export type ExportFailure = model.ExportFailure;
export const ExportOptions = model.ExportOptions;
export type ExportOptions = model.ExportOptions;
export const ExportResult = model.ExportResult;
export type ExportResult = model.ExportResult;
export const Photo = model.Photo;
export type Photo = model.Photo;

export const FaceCluster = storage.FaceCluster;
export type FaceCluster = storage.FaceCluster;
export type FaceDetection = storage.FaceDetection;
export type MarkChange = storage.MarkChange;
export type VLMRankingGroupRow = storage.VLMRankingGroupRow;
